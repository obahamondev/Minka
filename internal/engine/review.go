package engine

import (
	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/design"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/phase"
	"github.com/obahamondev/Minka/internal/store"
)

// The server owns workspace selection. A standalone installation lacking
// a tenant directory gets its own stable namespace per trusted binding.
func (p AgentPolicy) ReviewScope(i domain.Item) design.Scope {
	w := p.Workspace
	if w == "" {
		w = domain.Key("standalone.workspace.v1", i.Binding)
	}
	return design.Scope{Workspace: w, Project: i.Project, Ticket: i.Native, Revision: i.Revision, Input: domain.Key(i), Policy: domain.Key(p)}
}

// CheckSpec is called before the human gate and before granting a developer
// turn. The store's gate subject already pins the outer manifest including
// all the review files. Recompile the inner manifest from the pinned policy.
func (p AgentPolicy) CheckSpec(r *store.Run, b artifacts.Bundle, forDevelopment bool) error {
	if r == nil || r.Profile.Policy != domain.Key(p) || r.Item.Project != p.Project.Project || r.Profile.Base != p.Project.Base || r.Records["spec"].State != "succeeded" || !domain.Digest(r.Records["spec"].Output) {
		return domain.ErrStale
	}
	if forDevelopment {
		a := r.Records["spec_gate"]
		if a.State != "succeeded" || a.Approval == nil || a.Approval.Subject != a.Output || !domain.Digest(a.Approval.Evidence) {
			return domain.ErrDenied
		}
	}
	var d phase.Design
	if b.Decode("architecture.json", &d) != nil || d.Build != r.Profile.Build || d.Target != r.Profile.Target || domain.Key(d.Budget) != domain.Key(r.Workflow.Defaults.Budget) {
		return domain.ErrCorrupt
	}
	_, e := phase.VerifyReview(b, p.Project, p.ReviewScope(r.Item))
	return e
}
