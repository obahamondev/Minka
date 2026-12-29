package engine

import (
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/workflow"
	"os"
	"testing"
)

func sampleProject(t *testing.T) (Project, workflow.Workflow) {
	t.Helper()
	var p Project
	raw, e := os.ReadFile("../../testdata/project-preview.json")
	if e != nil || domain.Strict(raw, &p) != nil {
		t.Fatal("invalid example", e)
	}
	raw, e = os.ReadFile("../../workflows/project-preview.yaml")
	if e != nil {
		t.Fatal(e)
	}
	w, e := workflow.Parse(raw)
	if e != nil {
		t.Fatal(e)
	}
	return p, w
}
func TestProjectPins(t *testing.T) {
	p, w := sampleProject(t)
	report, e := p.Check(w)
	if e != nil || report.MaximumSpendMicros != 0 || report.QuotedMicros != 0 || report.RollbackReserveMicros != 0 || report.Authorized || report.ProductionEnabled || len(report.RoleSchemas) != 6 {
		t.Fatal(report, e)
	}
	second, e := p.Check(w)
	if e != nil || domain.Key(second) != domain.Key(report) {
		t.Fatal("unstable check", e)
	}
	for _, edit := range []func(*Project){
		func(p *Project) { p.Source.Scope = "other/repo"; p.Repository = p.Source },
		func(p *Project) { p.Review.Reviewers[0]++ },
		func(p *Project) { p.Worker = domain.Key("replacement") },
		func(p *Project) { p.Policy.AllowedChecks[0] = "other" },
	} {
		other, _ := sampleProject(t)
		edit(&other)
		check, e := other.Check(w)
		if e != nil || check.PolicyHash == report.PolicyHash || check.RunProfileHash == report.RunProfileHash {
			t.Fatal("unbound change", e)
		}
	}
	for name, edit := range map[string]func(*Project){
		"no cost":       func(p *Project) { p.Stage.CostMicros = nil },
		"budget":        func(p *Project) { p.Policy.Budget.Spend++ },
		"writable":      func(p *Project) { p.Source.AllowComments = true },
		"file":          func(p *Project) { p.Policy.AllowedFiles[1] = "../bad" },
		"scope":         func(p *Project) { p.Source.Scope = "other/repo" },
		"identity":      func(p *Project) { p.Review.Reviewers[0] = 0 },
		"production":    func(p *Project) { p.Production = &p.Stage },
		"shared worker": func(p *Project) { p.Checker = p.Worker },
		"protocol":      func(p *Project) { p.Protocol = "shell" },
	} {
		other, _ := sampleProject(t)
		edit(&other)
		if _, e := other.Check(w); e == nil {
			t.Fatal(name)
		}
	}
}
