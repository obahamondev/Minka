package console

import (
	"database/sql"
	"errors"
	"path"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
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
			if seen[row["id"]] || row["proposal"] != nil || row["answer"] != nil || row["allowed_decisions"] != nil || row["history"] != nil || row["title"] != nil {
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
	trace := view["history"].(object)
	if trace["title"] != draft.Title || trace["decided"] != nil || trace["requested"].(object)["occurred"] != float64(start.Unix()-880) {
		t.Fatal("invalid original request event")
	}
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

// Use an isolated temporary test project. A decision cannot borrow the
// occurrence time or actor of a different event.
func TestReviewHistoryRejectsBrokenLinks(t *testing.T) {
	a := setup(t)
	owner, other := a.person("creator", true), a.person("unrelated", false)
	_, _, base := owner.project()
	cfg, draft, _ := example(t)
	target := owner.publish(base, cfg, draft)
	ticket := owner.call(200, target, nil)["ticket"].(object)
	id := ticket["scope"].(object)["ticket"].(string)
	ask := owner.call(200, target+"/guidance", object{"revision": 1, "revision_digest": ticket["revision_digest"], "message": "Clarify the change"})["request"].(object)
	detail := base + "/inbox/" + ask["id"].(string)
	owner.call(200, detail+"/decision", object{"revision": 1, "subject": ask["subject"], "decision": "answer", "reason": "Explain the requirement", "answer": "Preserve existing items."})
	url := detail + "?at=" + owner.call(200, base+"/snapshot", nil)["cursor"].(string)
	other.call(404, url, nil)
	result := owner.call(200, url, nil)["history"].(object)
	if result["revision_digest"] != ticket["revision_digest"] || result["title"] != draft.Title || result["decided"] == nil {
		t.Fatal("missing bound decision")
	}
	// Exercise each invalid observation in a test transaction and roll it
	// back. The original response must still be readable at the same cursor.
	const prefix = "UPDATE events SET "
	const suffix = " WHERE workspace=? AND project=? AND ticket=? AND revision=1 AND kind='review_decided'"
	for _, tc := range []struct {
		name, field string
		value       any
	}{
		{"different actor", "actor", other.id},
		{"different subject", "subject", domain.Key("other request")},
		{"deadline equality", "occurred", int64(ask["expires"].(float64))},
		{"different state", "state", "approved"},
		{"no decision", "kind", "workflow_observed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stop := errors.New("rollback test observation")
			err := a.s.write(t.Context(), func(tx *sql.Tx) error {
				s := ticket["scope"].(object)
				q := request{tx: tx, c: a.Server, w: s["workspace"].(string), p: s["project"].(string), t: id}
				q.who.User.ID = owner.id
				row, e := readRequest(tx.QueryRow("SELECT "+inboxFields+" FROM inbox WHERE workspace=? AND project=? AND id=?", q.w, q.p, ask["id"]))
				if e != nil {
					return e
				}
				current, plan, e := q.current(1)
				if e != nil {
					return e
				}
				if _, e = tx.Exec(prefix+tc.field+"=?"+suffix, tc.value, q.w, q.p, id); e != nil {
					return e
				}
				if _, e = q.reviewHistory(current, plan, row); !errors.Is(e, domain.ErrCorrupt) {
					return errors.New("accepted invalid history")
				}
				return stop
			})
			if !errors.Is(err, stop) {
				t.Fatal(err)
			}
		})
	}
	owner.call(200, url, nil)
}
