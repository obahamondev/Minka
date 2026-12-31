package store

import (
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/workflow"
)

// Include the exact manifests, not merely the name of the last check.
// A new candidate, profile, check policy or environment changes the subject.
func (r *Run) gateEvidence(n workflow.Node) string {
	var required []string
	switch n.ID {
	case "split_gate":
		required = []string{"intake", "triage"}
	case "spec_gate":
		required = []string{"intake", "triage", "spec"}
	case "ci_merge_gate", "promotion_gate":
		required = []string{"spec", "spec_gate", "implement", "qa_plan", "qa_execute", "review", "ci"}
		if n.ID == "promotion_gate" {
			required = append(required, "ci_merge_gate", "merge", "post_merge_ci", "build", "staging", "verify_staging")
		}
	default:
		return ""
	}
	evidence := map[string]string{}
	for _, name := range required {
		rec := r.Records[name]
		if rec.State != "succeeded" || !domain.Digest(rec.Output) {
			return ""
		}
		evidence[name] = rec.Output
	}
	return domain.Key("gate.v1", n.ID, n.Bind, r.Pin, r.Profile, evidence)
}
func (r *Run) gateSubject(n workflow.Node, w *Wait) string {
	base := domain.Key(r.ID, n.ID, w.Kind, r.Input(n), w.Cursor, r.Profile.Policy, r.Deadline)
	if w.Evidence == "" {
		return base
	}
	return domain.Key(base, w.Evidence, w.Expires)
}
func (r *Run) validGate(n workflow.Node, w *Wait) bool {
	if w == nil || n.Kind != "wait" || n.ID == "children" || n.ID != w.Node || n.ID != w.Kind || w.Watch != nil || w.Cursor < 1 || w.Cursor > r.Version || w.Expires > r.Deadline || w.Expires <= r.Created || r.gateSubject(n, w) != w.Subject {
		return false
	}
	// Legacy template waits can be completed offline. Old live grants cannot
	// authorize a new side effect with a weaker evidence binding.
	if w.Evidence == "" {
		return r.Workflow.Mode == "fixture"
	}
	return domain.Digest(w.Evidence) && w.Evidence == r.gateEvidence(n)
}
