package console

import (
	"database/sql"
	"net/url"
	"testing"

	"github.com/obahamondev/Minka/internal/domain"
)

func TestProjectHistoryAndDirectory(t *testing.T) {
	a := setup(t)
	owner := a.person("lead", true)
	reader := a.person("reader", false)
	outsider := a.person("outside", false)
	w, p, base := owner.project()
	people := api + "/workspaces/" + w + "/members"
	outsider.call(404, people, nil)
	outsider.call(404, base+"/timeline", nil)
	owner.grant(w, p, "viewer", 0, reader)
	reader.call(403, people, nil)
	list := owner.call(200, people, nil)
	m := list["members"].([]any)
	if len(m) != 2 || list["membership_version"] != float64(1) || m[1].(map[string]any)["projects"].([]any)[0] != p {
		t.Fatalf("wrong membership projection")
	}
	owner.call(410, people+"?after=lead&at=0", nil)
	next := owner.call(200, people+"?after=lead&at=1", nil)
	if len(next["members"].([]any)) != 1 {
		t.Fatal("member cursor ignored")
	}
	if e := a.s.write(t.Context(), func(tx *sql.Tx) error {
		q := request{tx: tx, w: w, p: p, now: a.s.now().Unix()}
		q.who.User.ID = owner.id
		for i := 0; i < 130; i++ {
			if e := q.emit(0, "project_updated", "intake", "configured", domain.Key("update", i)); e != nil {
				return e
			}
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	recent := reader.call(200, base+"/timeline", nil)
	events := recent["events"].([]any)
	if len(events) != 128 || events[0].(map[string]any)["sequence"] != float64(4) || events[127].(map[string]any)["sequence"] != float64(131) {
		t.Fatal("missing or unordered event")
	}
	cursor := url.QueryEscape(recent["before"].(string))
	older := reader.call(200, base+"/timeline?before="+cursor, nil)
	if len(older["events"].([]any)) != 3 || older["before"] != nil {
		t.Fatal("duplicate or missing history")
	}
	reader.call(410, base+"/timeline?before="+w+".elsewhere.1", nil)
	reader.call(400, base+"/timeline?before="+cursor+"&before="+cursor, nil)
	download := base + "/timeline/export"
	ids := object{"through": older["through"], "sequences": []int{1, 3}}
	reader.call(403, download, ids)
	outsider.call(404, download, ids)
	owner.call(410, download, object{"through": w + ".elsewhere.3", "sequences": []int{1}})
	owner.call(410, download, object{"through": w + "." + p + ".132", "sequences": []int{132}})
	for _, bad := range [][]int{{}, {-1}, {4}, {3, 2}, {1, 1}} {
		owner.call(400, download, object{"through": older["through"], "sequences": bad})
	}
	owner.call(400, download, object{"through": recent["through"], "sequences": []int{3}})
	result := owner.call(200, download, ids, "reviewed-page-1")
	copy := owner.call(200, download, ids, "reviewed-page-1")
	if copy["digest"] != result["digest"] || !domain.Digest(result["digest"].(string)) {
		t.Fatal("changed export")
	}
	payload := result["payload"].(object)
	exported := payload["events"].([]any)
	if len(exported) != 2 || exported[0].(object)["actor"] != nil || exported[1].(object)["sequence"] != float64(3) || exported[1].(object)["level"] != "info" {
		t.Fatal("unexpected exported fields")
	}
	owner.grant(w, p, "remove", 1, reader)
	reader.call(404, base+"/timeline?before="+cursor, nil)
}

func TestControlEventLevel(t *testing.T) {
	for state, want := range map[string]string{"blocked": "warn", "review_rejected": "warn", "unknown": "warn", "unverified": "warn", "rate_limited": "warn", "access_denied": "error", "failed": "error", "approved": "info", "unblocked": "info"} {
		if eventLevel("observed", state) != want {
			t.Fatal(state)
		}
	}
	if eventLevel("provider_failure", "blocked") != "error" {
		t.Fatal("precedence")
	}
}
