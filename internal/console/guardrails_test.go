package console

import (
	"maps"
	"testing"
	"time"
)

func (u client) draftPolicy(base string, version int, cfg Config) (object, object) {
	u.t.Helper()
	body := object{"expected_version": version, "config": cfg}
	view := u.call(200, base+"/configure/preview", body)
	if view["provider_requests"] != float64(0) || view["model_turns"] != float64(0) || view["applied"] != false || view["execution_authorized"] != false {
		u.t.Fatal("preview side effect")
	}
	body["accepted"], body["justification"], body["preview_digest"] = true, "Adjust the reviewed project envelope", view["preview_digest"]
	return body, view["impact"].(object)
}
func (u client) proposePolicy(base string, cfg Config) (string, object) {
	u.t.Helper()
	body, impact := u.draftPolicy(base, 1, cfg)
	if impact["independent_review"] != true || impact["blocked"] != false {
		u.t.Fatal("unsafe impact")
	}
	got := u.call(200, base+"/configure", body)
	r := got["request"].(object)
	if got["applied"] != false || r["status"] != "pending" {
		u.t.Fatal("applied before approval")
	}
	return base + "/guardrails/" + r["id"].(string) + "/decision", object{
		"expected_version": 1, "accepted": true, "subject": r["subject"], "decision": "approve", "reason": "Reviewed the pinned project policy",
	}
}

func TestPolicyReviewAcrossRestart(t *testing.T) {
	a := setup(t)
	owner, other, admin := a.person("policy-owner", true), a.person("policy-reader", false), a.person("policy-admin", false)
	w, p, base := owner.project()
	owner.grant(w, p, "admin", 0, admin)
	cfg, d, _ := example(t)
	ticket := owner.publish(base, cfg, d)
	before := owner.call(200, base+"/snapshot", nil)
	cfg.MaxTokens--
	basic := object{"expected_version": 1, "config": cfg}
	owner.call(403, base+"/configure", basic)
	other.call(404, base+"/guardrails", nil)
	other.call(404, base+"/configure/preview", basic)
	body, impact := owner.draftPolicy(base, 1, cfg)
	if impact["affected_tickets"] != float64(1) || impact["independent_review"] != true || impact["blocked"] != false ||
		owner.call(200, base+"/snapshot", nil)["sequence"] != before["sequence"] {
		t.Fatal("incorrectly simulated a policy")
	}
	admin.call(409, base+"/configure", body)
	changed := maps.Clone(body)
	next := cfg
	next.MaxTokens--
	changed["config"] = next
	owner.call(409, base+"/configure", changed)
	got := owner.call(200, base+"/configure", body, "policy-request")
	id := got["request"].(object)["id"]
	if owner.call(200, base+"/configure", body, "policy-request")["request"].(object)["id"] != id {
		t.Fatal("new review on replay")
	}
	owner.call(409, base+"/configure", body)
	if e := a.s.Close(); e != nil {
		t.Fatal(e)
	}
	a.open()
	view := admin.call(200, base+"/guardrails", nil)
	r := view["reviews"].([]any)[0].(object)
	if len(view["history"].([]any)) != 1 || r["id"] != id || r["status"] != "pending" {
		t.Fatal("lost review")
	}
	path := base + "/guardrails/" + id.(string) + "/decision"
	decision := object{"expected_version": 1, "accepted": true, "subject": r["subject"], "decision": "approve", "reason": "Reviewed the impact"}
	owner.call(403, path, decision)
	other.call(404, path, decision)
	wrong := maps.Clone(decision)
	wrong["subject"] = body["preview_digest"]
	admin.call(409, path, wrong)
	out := admin.call(200, path, decision, "decision-policy")
	if out["applied"] != true || out["worker_authorized"] != false || out["execution_authorized"] != false ||
		admin.call(200, path, decision, "decision-policy")["subject"] != r["subject"] {
		t.Fatal("decision replay or extra authority")
	}
	admin.call(409, path, decision)
	h := owner.call(200, base+"/guardrails", nil)
	versions := h["history"].([]any)
	if len(versions) != 2 || versions[0].(object)["plan"].(object)["digest"] != impact["after"].(object)["digest"] ||
		h["reviews"].([]any)[0].(object)["responder"] != admin.id {
		t.Fatal("incorrect revision")
	}
	detail := owner.call(200, ticket, nil)
	board := owner.call(200, base+"/snapshot", nil)["tickets"].([]any)[0].(object)
	if detail["read_only"] != true || board["read_only"] != true || board["can_preview_transition"] != false {
		t.Fatal("superseded policy still writable")
	}
	if detail["plan"].(object)["digest"] != impact["before"].(object)["digest"] {
		t.Fatal("old ticket silently migrated")
	}
}

func TestPolicyLimitsAndStaleReview(t *testing.T) {
	a := setup(t)
	owner, admin := a.person("operator", true), a.person("reviewer", false)
	w, p, base := owner.project()
	owner.grant(w, p, "admin", 0, admin)
	cfg, d, _ := example(t)
	owner.call(200, base+"/configure", object{"config": cfg, "expected_version": 0})
	exceed := cfg
	exceed.MaxCloudUSD = 1
	owner.call(403, base+"/configure/preview", object{"expected_version": 1, "config": exceed})
	_, noChange := owner.draftPolicy(base, 1, cfg)
	if noChange["blocked"] != true {
		t.Fatal("no-op policy rotation")
	}
	cfg.Target = "vercel"
	path, decision := owner.proposePolicy(base, cfg)
	owner.call(200, base+"/tickets/preview", object{"expected_version": 1, "draft": d})
	admin.call(409, path, decision)
	path, decision = owner.proposePolicy(base, cfg)
	d.Title = "Replacement preview"
	owner.call(200, base+"/tickets/preview", object{"expected_version": 1, "draft": d})
	admin.call(409, path, decision)
	path, decision = owner.proposePolicy(base, cfg)
	owner.grant(w, p, "viewer", 1, admin)
	admin.call(403, path, decision)
	admin.call(403, base+"/guardrails", nil)
	owner.grant(w, p, "admin", 2, admin)
	admin.call(409, path, decision)
	path, decision = owner.proposePolicy(base, cfg)
	end := a.s.now().Add(time.Duration(previewLifetime) * time.Second)
	a.s.now = func() time.Time { return end }
	admin.call(409, path, decision)
	if len(owner.call(200, base+"/guardrails", nil)["history"].([]any)) != 1 {
		t.Fatal("stale policy applied")
	}
}

func TestPolicyTighteningAndRejection(t *testing.T) {
	a := setup(t)
	owner, admin := a.person("operator", true), a.person("reviewer", false)
	w, p, base := owner.project()
	owner.grant(w, p, "admin", 0, admin)
	cfg, _, _ := example(t)
	owner.call(200, base+"/configure", object{"config": cfg, "expected_version": 0})
	change := cfg
	change.Model = "different"
	path, decision := owner.proposePolicy(base, change)
	decision["decision"] = "reject"
	if admin.call(200, path, decision)["applied"] != false {
		t.Fatal("rejected policy applied")
	}
	path, decision = owner.proposePolicy(base, change)
	decision["decision"] = "withdraw"
	admin.call(403, path, decision)
	owner.call(200, path, decision)
	cfg.MaxTokens--
	body, impact := owner.draftPolicy(base, 1, cfg)
	if impact["independent_review"] != false || owner.call(200, base+"/configure", body)["applied"] != true {
		t.Fatal("unused policy tightening")
	}
}
