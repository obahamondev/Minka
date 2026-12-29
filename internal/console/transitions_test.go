package console

import (
	"errors"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/store"
)

func TestCreatorStageImpactAndRevision(t *testing.T) {
	a := setup(t)
	builder, reviewer := a.person("owner", true), a.person("reviewer", false)
	w, p, base := builder.project()
	cfg, d, _ := example(t)
	path := builder.publish(base, cfg, d)
	builder.grant(w, p, "admin", 0, reviewer)
	row := func(u client) object { return u.call(200, base+"/snapshot", nil)["tickets"].([]any)[0].(object) }
	first := row(builder)
	// The same cached ledger bytes are shared here. Permissions must always
	// come from a current membership and creator check.
	outsider := a.person("outsider", false)
	outsider.call(404, base+"/snapshot", nil)
	if first["can_preview_transition"] != true || row(reviewer)["can_preview_transition"] != false || first["phase"] != "intake" {
		t.Fatal("wrong board scope")
	}
	ticket := builder.call(200, path, nil)["ticket"].(object)
	move := func(current object, target string) object {
		return object{"revision": 1, "revision_digest": ticket["revision_digest"], "message": "Review the requested scope and check prerequisites", "justification": "Reconcile the contract with client requirements", "transition": object{
			"from": current["phase"], "to": target, "run_version": current["run_version"], "policy_digest": current["policy_digest"],
		}}
	}
	api := path + "/transitions"
	forward := move(first, "deploy")
	reviewer.call(403, api+"/preview", forward)
	builder.call(400, path+"/guidance/preview", forward)
	blocked := builder.call(200, api+"/preview", forward)
	impact := blocked["transition"].(object)
	if blocked["next"] != "resolve_blockers" || blocked["preview_digest"] != nil || blocked["execution_authorized"] != false || impact["direction"] != "advance" || !slices.Contains(impact["outstanding"].([]any), any("spec_gate")) || !slices.Contains(impact["hard_gates"].([]any), any("build")) {
		t.Fatal("advance evaded gates", blocked)
	}
	forward["accepted"] = true
	forward["preview_digest"] = domain.Key("unissued")
	builder.call(422, api, forward)
	if row(builder)["phase"] != "intake" || len(builder.call(200, base+"/inbox", nil)["requests"].([]any)) != 0 {
		t.Fatal("preview moved ticket")
	}

	db, e := a.s.ledger(t.Context(), p)
	if e != nil {
		t.Fatal(e)
	}
	l, e := db.Claim(t.Context(), first["run_id"].(string), time.Minute)
	if !errors.Is(e, domain.ErrDenied) || l != nil {
		t.Fatal("inbox allowed execution")
	}
	db.Close()
	stale := move(first, "build")
	stale["transition"].(object)["run_version"] = 101
	builder.call(409, api+"/preview", stale)
	builder.call(400, api+"/preview", move(first, "intake"))
	restart := move(first, "intake")
	restart["transition"].(object)["repeat_current"] = true
	preview := builder.call(200, api+"/preview", restart)
	if preview["next"] != "confirm_change" || preview["transition"].(object)["direction"] != "restart" || len(preview["affected_outputs"].([]any)) != 0 ||
		preview["impact"].(object)["additional_tokens"] != nil || preview["impact"].(object)["additional_usd_micros"] != nil {
		t.Fatal("bad restart", preview)
	}
	restart["preview_digest"] = preview["preview_digest"]
	builder.call(403, api, restart)
	restart["accepted"] = true
	reviewer.call(403, api, restart)
	tampered := maps.Clone(restart)
	tampered["message"] = "Another change"
	builder.call(409, api, tampered)
	review := builder.call(200, api, restart, "transition-01")["request"].(object)
	if row(builder)["revision"] != float64(1) || builder.call(200, api, restart, "transition-01")["request"].(object)["id"] != review["id"] {
		t.Fatal("premature or duplicate transition")
	}
	builder.call(409, api, restart)
	decision := object{"revision": 1, "decision": "approve", "reason": "Reviewed the affected inputs and outputs", "subject": review["subject"]}
	endpoint := base + "/inbox/" + review["id"].(string) + "/decision"
	builder.call(403, endpoint, decision)
	r := reviewer.call(200, endpoint, decision)
	if r["execution_authorized"] != false || r["revision"] != float64(2) || row(builder)["phase"] != "intake" || builder.call(200, path+"?revision=1", nil)["ticket"].(object)["revision_digest"] != ticket["revision_digest"] {
		t.Fatal("lost prior history or forged execution", r)
	}
	builder.call(409, api+"/preview", move(first, "build"))
}

func TestStagePlanFromPinnedDAG(t *testing.T) {
	a := setup(t)
	pin := domain.Key("policy")
	run := &store.Run{Profile: store.Profile{Policy: pin}, Version: 3, Workflow: a.graph, Records: map[string]store.Record{"intake": {State: "succeeded", Output: domain.Key("intake")}}}
	if runStage(run) != "triage" {
		t.Fatal("wrong selector")
	}
	move := stageRequest{From: "triage", To: "intake", RunVersion: 3, Policy: pin}
	impact, e := stagePlan(run, move)
	if e != nil || impact.Direction != "restart" || impact.Entry != "intake" || len(impact.Blockers) != 0 {
		t.Fatal(impact, e)
	}
	move.To = "implement"
	impact, e = stagePlan(run, move)
	if e != nil || impact.Direction != "advance" || !slices.Contains(impact.Outstanding, "spec_gate") || slices.Contains(impact.Outstanding, "intake") {
		t.Fatal(impact, e)
	}
	run.Wait = &store.Wait{Node: "spec_gate"}
	if _, e = stagePlan(run, move); !errors.Is(e, domain.ErrStale) {
		t.Fatal("stale source accepted", e)
	}
	if runStage(run) != "spec" || phaseFor("investigate") != "triage" || phaseFor("local_build") != "build" || phaseFor("future") != "" {
		t.Fatal("incorrect projection")
	}
}
