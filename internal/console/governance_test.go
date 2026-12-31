package console

import (
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/store"
)

func (u client) acceptChange(path string, body object) object {
	u.t.Helper()
	preview := u.call(200, path+"/guidance/preview", body)
	if preview["next"] != "confirm_change" || preview["execution_authorized"] != false || preview["preview_digest"] == nil {
		u.t.Fatal("missing confirmation step")
	}
	confirm := maps.Clone(body)
	confirm["preview_digest"], confirm["accepted"] = preview["preview_digest"], true
	return confirm
}

func TestGovernancePreviewAndReview(t *testing.T) {
	a := setup(t)
	builder := a.person("builder", true)
	reviewer := a.person("reviewer", false)
	w, p, base := builder.project()
	cfg, d, _ := example(t)
	path := builder.publish(base, cfg, d)
	url := path + "/governance"
	reviewer.call(404, url, nil)
	builder.grant(w, p, "admin", 0, reviewer)
	before := builder.call(200, url, nil)
	if before["can_request_change"] != true || reviewer.call(200, url, nil)["can_request_change"] != false || before["execution_authorized"] != false {
		t.Fatal("creator authority")
	}
	change := object{"revision": 1, "revision_digest": before["revision_digest"], "message": "Change the readiness response", "justification": "Consumers need a stable error response", "restart_node": "build", "after": []string{"GET /ready returns a stable response"}}
	previewURL, submit := path+"/guidance/preview", path+"/guidance"
	reviewer.call(403, previewURL, change)
	builder.call(403, submit, change)
	preview := builder.call(200, previewURL, change, "preview-01")
	replay := builder.call(200, previewURL, change, "preview-01")
	impact, budget := preview["impact"].(object), preview["budget"].(object)
	if preview["preview_digest"] != replay["preview_digest"] || preview["next"] != "confirm_change" || preview["request"] != nil ||
		impact["restart_node"] != "spec" || len(impact["gates"].([]any)) == 0 || impact["additional_tokens"] != nil ||
		budget["remaining_tokens"] != nil || budget["remaining_cloud_usd_micros"] != nil || budget["max_turns"] != float64(cfg.MaxTurns) ||
		len(budget["blockers"].([]any)) != 0 || len(builder.call(200, url, nil)["requests"].([]any)) != 0 {
		t.Fatal("preview mutated, missing gates or unobserved charge")
	}
	// A later restart cannot waive earlier protected checks.
	for _, required := range []string{"spec_gate", "qa_execute", "ci", "build"} {
		if !slices.Contains(preview["remaining_checks"].([]any), any(required)) {
			t.Fatal("missing required check", required)
		}
	}
	confirm := maps.Clone(change)
	confirm["preview_digest"] = preview["preview_digest"]
	builder.call(403, submit, confirm)
	confirm["accepted"] = true
	different := maps.Clone(confirm)
	different["after"] = []string{"Different contract"}
	builder.call(409, submit, different)
	reviewer.call(403, submit, confirm)
	got := builder.call(200, submit, confirm, "submit-01")["request"].(object)
	if builder.call(200, submit, confirm, "submit-01")["request"].(object)["subject"] != got["subject"] {
		t.Fatal("changed subject on replay")
	}
	builder.call(409, submit, confirm)
	proposal := got["proposal"].(object)
	if proposal["accepted"] != true || proposal["preview_digest"] != preview["preview_digest"] || proposal["review_context"] == nil {
		t.Fatal("unbound preview")
	}
	view := reviewer.call(200, url, nil)
	requests := view["requests"].([]any)
	if len(requests) != 1 || len(requests[0].(object)["allowed_decisions"].([]any)) != 2 ||
		len(builder.call(200, url, nil)["requests"].([]any)[0].(object)["allowed_decisions"].([]any)) != 0 ||
		view["timeline"].(object)["latest"].(object)["evidence"] != got["subject"] {
		t.Fatal("missing actor-specific decisions or event references")
	}
	decisionPath := base + "/inbox/" + got["id"].(string) + "/decision"
	body := object{"revision": 1, "decision": "approve", "subject": got["subject"], "reason": "Impact and acceptance reviewed"}
	builder.call(403, decisionPath, body)
	ask := builder.call(200, submit, object{"revision": 1, "revision_digest": before["revision_digest"], "message": "Clarify the change"})["request"].(object)
	approved := reviewer.call(200, decisionPath, body, "decision-01")
	reviewer.call(200, decisionPath, body, "decision-01")
	reviewer.call(409, decisionPath, body)
	builder.call(409, base+"/inbox/"+ask["id"].(string)+"/decision", object{"revision": 1, "subject": ask["subject"], "decision": "answer", "reason": "Late response", "answer": "clarify"})
	history := builder.call(200, url+"?revision=1", nil)
	next := builder.call(200, url, nil)
	if approved["execution_authorized"] != false || approved["revision"] != float64(2) ||
		history["can_request_change"] != false || history["revision_digest"] != before["revision_digest"] ||
		history["requests"].([]any)[0].(object)["status"] != "superseded" ||
		history["requests"].([]any)[1].(object)["status"] != "approved" ||
		history["timeline"].(object)["latest"].(object)["action"] != "review_superseded" ||
		history["timeline"].(object)["cache_key"] == next["timeline"].(object)["cache_key"] ||
		next["scope"].(object)["revision"] != float64(2) || len(next["requests"].([]any)) != 0 {
		t.Fatal("revision isolation or unsafe execution")
	}
	cursor := reviewer.call(200, base+"/snapshot", nil)["cursor"].(string)
	detail := reviewer.call(200, base+"/inbox/"+got["id"].(string)+"?at="+cursor, nil)
	trace := detail["history"].(object)
	if trace["title"] != d.Title || trace["revision_digest"] != before["revision_digest"] || trace["revision_digest"] == next["revision_digest"] || len(detail["allowed_decisions"].([]any)) != 0 {
		t.Fatal("historical request adopted the new revision")
	}
	thread1 := reviewer.call(200, path+"/thread?revision=1&at="+cursor, nil)
	timeline := thread1["entries"].([]any)
	var requestsSeen, replies int
	for _, entry := range timeline {
		row := entry.(object)
		if row["subject"] == got["subject"] {
			k := map[string]string{"review_requested": "requested", "review_decided": "decided"}[row["action"].(string)]
			if k != "" {
				stamp := trace[k].(object)
				if len(stamp) != 2 || stamp["sequence"] != row["sequence"] || stamp["occurred"] != row["occurred"] {
					t.Fatal("inbox disagrees with the thread")
				}
			}
		}
		switch row["action"] {
		case "review_requested":
			requestsSeen++
			if row["source"] != "creator" || row["yours"] == true || row["message"] == nil || row["proposal"] != nil || row["actor"] != nil {
				t.Fatal("invalid message projection")
			}
		case "review_decided":
			replies++
			if row["source"] != "reviewer" || row["yours"] != true || row["reason"] != body["reason"] || row["subject"] != body["subject"] || row["state"] != "approved" {
				t.Fatal("lost independent decision")
			}
		}
	}
	if requestsSeen != 2 || replies != 1 || thread1["execution_authorized"] != false {
		t.Fatal("lost ticket conversation")
	}
	for _, v := range builder.call(200, path+"/thread?revision=2&at="+cursor, nil)["entries"].([]any) {
		if v.(object)["message"] != nil || v.(object)["reason"] != nil {
			t.Fatal("another revision leaked into thread")
		}
	}
	meters := reviewer.call(200, base+"/metrics?at="+cursor, nil)["tickets"].([]any)
	if len(meters) != 1 || meters[0].(object)["revision"] != float64(2) || meters[0].(object)["usage"].(object)["recorded_revisions"] != float64(2) {
		t.Fatal("rollup dropped or duplicated revision accounting")
	}
}

func TestGovernancePreviewExpiryAndAuthority(t *testing.T) {
	a := setup(t)
	owner, editor := a.person("owner", true), a.person("editor", false)
	w, p, base := owner.project()
	owner.grant(w, p, "editor", 0, editor)
	cfg, d, _ := example(t)
	owner.call(200, base+"/configure", object{"expected_version": 0, "config": cfg})
	ticketPreview := editor.call(200, base+"/tickets/preview", object{"expected_version": 1, "draft": d})
	path := base + "/tickets/" + editor.call(200, base+"/tickets/confirm", object{"digest": ticketPreview["digest"]})["ticket"].(string)
	scope := editor.call(200, path+"/governance", nil)
	body := object{"revision": 1, "revision_digest": scope["revision_digest"], "message": "Use stable error codes", "restart_node": "spec", "justification": "Readability"}
	needReason := maps.Clone(body)
	delete(needReason, "justification")
	ask := editor.call(200, path+"/guidance", needReason)["request"].(object)
	respond := base + "/inbox/" + ask["id"].(string) + "/decision"
	answer := object{"revision": 1, "subject": ask["subject"], "decision": "answer", "reason": "Clarify expected result", "answer": body["justification"]}
	editor.call(403, respond, object{"revision": 1, "subject": ask["subject"], "decision": "approve", "reason": "Cannot advance"})
	response := editor.call(200, respond, answer, "response-01")
	if response["answer_digest"] != editor.call(200, respond, answer, "response-01")["answer_digest"] || response["continued"] != false || response["execution_authorized"] != false {
		t.Fatal("answer replay or authority")
	}
	editor.call(409, respond, answer)
	first := editor.acceptChange(path, response["draft_guidance"].(object))
	owner.grant(w, p, "viewer", 1, editor)
	editor.call(403, path+"/guidance", first)
	owner.grant(w, p, "editor", 2, editor)
	editor.call(409, path+"/guidance", first)
	second := editor.acceptChange(path, body)
	late := a.s.now().Add(time.Duration(previewLifetime) * time.Second)
	a.s.now = func() time.Time { return late }
	editor.call(409, path+"/guidance", second)
	reviewer := a.person("policy-reviewer", false)
	owner.grant(w, p, "admin", 3, reviewer)
	fresh := editor.acceptChange(path, body)
	cfg.MaxTokens--
	reviewPath, decision := owner.proposePolicy(base, cfg)
	reviewer.call(200, reviewPath, decision)
	editor.call(409, path+"/guidance", fresh)
	v := editor.call(200, path+"/governance", nil)
	if v["can_request_change"] != false || len(v["requests"].([]any)) != 1 || v["requests"].([]any)[0].(object)["status"] != "answered" {
		t.Fatal("stale submission altered the ticket")
	}
}

func TestReviewBudgetLimits(t *testing.T) {
	cfg := Config{MaxTokens: 50, MaxTurns: 2, MaxSeconds: 90}
	if !slices.Contains(budgetForReview(cfg, nil).Blockers, "admission_pending") {
		t.Fatal("missing ledger")
	}
	tokens := int64(19)
	obs := store.Observation{Run: &store.Run{Version: 4, State: "waiting"}, Budget: store.TicketBudget{ReservedTurns: 1, ObservedTokens: &tokens}}
	b := budgetForReview(cfg, &obs)
	if len(b.Blockers) != 0 || *b.RemainingTurns != 1 || *b.RemainingTokens != 31 || b.Usage.EstimatedMicros != nil || b.Usage.SettledMicros != nil {
		t.Fatal("reserve accounting")
	}
	for _, tc := range []struct {
		u    store.TicketBudget
		want string
	}{
		{store.TicketBudget{ReservedTurns: 2}, "budget_exhausted"},
		{store.TicketBudget{QuotaStopped: true}, "budget_exhausted"},
		{store.TicketBudget{ObservedTokens: &cfg.MaxTokens}, "budget_exhausted"},
		{store.TicketBudget{UnknownUsage: true}, "usage_unresolved"},
		{store.TicketBudget{UnsettledOperations: 1}, "review_cloud_spend"},
	} {
		obs.Budget = tc.u
		if !slices.Contains(budgetForReview(cfg, &obs).Blockers, tc.want) {
			t.Fatal(tc.want)
		}
	}
	obs.Budget = store.TicketBudget{}
	obs.Run.Active = "implement"
	if !slices.Contains(budgetForReview(cfg, &obs).Blockers, "run_in_flight") {
		t.Fatal("in-flight work")
	}
}
