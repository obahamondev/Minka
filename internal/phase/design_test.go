package phase

import (
	"github.com/obahamondev/Minka/internal/domain"
	"testing"
)

func TestPlanBoundaries(t *testing.T) {
	b := domain.Budget{Turns: 5, Attempts: 1, Seconds: 60}
	p := Policy{"demo", "431dff1773ff8d991c3494966511c099733a6c0e", "lambda", []string{"http"}, []string{"main.go"}, b, true}
	d := Design{Project: p.Project, Base: p.Base, Revision: "v1", Requirement: "AC", Outcome: "healthy", Risk: "low", Rollout: "stage", Rollback: "prior version", Runtime: "go", Artifact: "lambda_zip", Build: "lambda", Target: p.Target, Staging: "preview", Data: "none", Security: "private", Availability: "single region", Decision: "bounded request", Migration: "none", Alternatives: []string{"container"}, NonGoals: []string{"mutation"}, Interfaces: []string{"HTTP"}, Criteria: []Criterion{{"A", "GET /", "200", "staging", "http"}}, Tasks: []Task{{ID: "handler", Criteria: []string{"A"}, Files: []string{"main.go"}}}, Budget: b, CostMicros: new(int64)}
	first, e := d.Assess(p)
	if e != nil || first.Review {
		t.Fatal(e)
	}
	d.CostMicros = nil
	d.Revision = "v2"
	second, e := d.Assess(p)
	if e != nil || !second.Review || first.Digest == second.Digest {
		t.Fatal("stale or unpriced plan")
	}
	d.Rollback = ""
	if _, e = d.Assess(p); e == nil {
		t.Fatal("missing rollback")
	}
}
