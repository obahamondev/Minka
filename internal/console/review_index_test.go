package console

import (
	"database/sql"
	"path"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/guidance"
)

func TestReviewIndexAndScopedDetail(t *testing.T) {
	a := setup(t)
	owner := a.person("builder", true)
	other := a.person("reviewer", false)
	w, p, base := owner.project()
	cfg, draft, _ := example(t)
	ticket := path.Base(owner.publish(base, cfg, draft))
	start := a.s.now()
	a.s.now = func() time.Time { return start }
	old := owner.call(200, base+"/snapshot", nil)["cursor"].(string)
	var ids []string
	err := a.s.write(t.Context(), func(tx *sql.Tx) error {
		q := request{tx: tx, c: a.Server, w: w, p: p, t: ticket}
		q.who.User.ID = owner.id
		current, plan, e := q.current(1)
		if e != nil {
			return e
		}
		for i := range 105 {
			q.now = start.Unix() - 880 + int64(i)
			impact := guidance.Proposal{Scope: current.Scope, Kind: guidance.Change, RequiresApproval: true, WorkflowDigest: plan.Workflow}
			if i == 75 {
				impact.Risks = []string{"Requires a new check"}
			}
			x, e := q.requestReview(current, plan, guidance.Change, proposal{Message: "Review synthetic change", Impact: impact})
			if e != nil {
				return e
			}
			ids = append(ids, x.ID)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	cursor := owner.call(200, base+"/snapshot", nil)["cursor"].(string)
	endpoint := base + "/inbox/index?at="
	list := endpoint + cursor
	detail := base + "/inbox/" + ids[0] + "?at=" + cursor
	owner.call(410, endpoint+old, nil)
	owner.call(400, list+"&at="+cursor, nil)
	other.call(404, list, nil)
	other.call(404, detail, nil)
	owner.grant(w, p, "admin", 0, other)
	head := owner.call(200, list, nil)
	entries := head["requests"].([]any)
	if head["pending"] != float64(105) || head["total"] != float64(105) || len(entries) != 25 || entries[0].(object)["id"] != ids[75] || entries[1].(object)["id"] != ids[0] || entries[0].(object)["recorded_risk"] != true {
		t.Fatal("incorrect priority or totals")
	}
	seen := map[any]bool{}
	for offset := 0; offset < 105; offset += 25 {
		page := head
		if offset != 0 {
			page = owner.call(200, list+"&offset="+strconv.Itoa(offset)+"&pin="+head["pin"].(string), nil)
		}
		for _, card := range page["requests"].([]any) {
			row := card.(object)
			if seen[row["id"]] || row["proposal"] != nil || row["answer"] != nil || row["allowed_decisions"] != nil {
				t.Fatal("duplicate or expanded card")
			}
			seen[row["id"]] = true
		}
	}
	if len(seen) != len(ids) {
		t.Fatal("missing cards")
	}
	next := list + "&offset=25&pin=" + head["pin"].(string)
	other.call(410, next, nil)
	if len(owner.call(200, detail, nil)["allowed_decisions"].([]any)) != 0 {
		t.Fatal("self approval")
	}
	view := other.call(200, detail, nil)
	if view["id"] != ids[0] || view["subject"] != entries[1].(object)["subject"] || !slices.Contains(view["allowed_decisions"].([]any), any("approve")) {
		t.Fatal("lost older review")
	}
	a.s.now = func() time.Time { return start.Add(21 * time.Second) }
	owner.call(410, next, nil)
	expired := other.call(200, detail, nil)
	if expired["status"] != "expired" || len(expired["allowed_decisions"].([]any)) != 0 {
		t.Fatal("stale advice")
	}
	owner.grant(w, p, "remove", 1, other)
	other.call(404, detail, nil)
}
