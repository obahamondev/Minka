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
	owner.grant(w, p, "remove", 1, reader)
	reader.call(404, base+"/timeline?before="+cursor, nil)
}
