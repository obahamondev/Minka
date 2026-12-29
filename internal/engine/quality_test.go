package engine

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/obahamondev/Minka/internal/agent"
	"github.com/obahamondev/Minka/internal/design"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/phase"
	"github.com/obahamondev/Minka/internal/store"
)

func sampleChecks(req QualityRequest) (QualityReport, []byte) {
	log := []byte("internal runner detail must never enter prompt")
	report := QualityReport{Subject: domain.Key(req), SHA: req.Head, CommandHash: domain.Key("protected checks"), LogDigest: domain.Hash(log)}
	for _, c := range req.Criteria {
		report.Cases = append(report.Cases, CaseResult{Criterion: c.ID, Check: c.Check, Status: "passed"})
	}
	return report, log
}
func TestCheckOutcomes(t *testing.T) {
	req := QualityRequest{Head: strings.Repeat("a", 40), Criteria: []phase.Criterion{{ID: "AC1", Check: "http"}, {ID: "AC2", Check: "missing"}}}
	for _, v := range []struct {
		name, want string
		change     func(*QualityReport)
	}{
		{"green", "ok", func(*QualityReport) {}},
		{"nonzero-pass-text", "blocked", func(r *QualityReport) { r.Exit = 1 }},
		{"skip", "blocked", func(r *QualityReport) { r.Cases[0].Status = "skipped"; r.Cases[0].Reason = "unavailable" }},
		{"failed", "rework", func(r *QualityReport) { r.Cases[1].Status = "failed"; r.Cases[1].Reason = "assertion" }},
		{"duplicate", "", func(r *QualityReport) { r.Cases[0] = r.Cases[1] }},
		{"absent", "", func(r *QualityReport) { r.Cases = r.Cases[:1] }},
		{"missing-reason", "", func(r *QualityReport) { r.Cases[0].Status = "skipped" }},
		{"stale-sha", "", func(r *QualityReport) { r.SHA = strings.Repeat("b", 40) }},
		{"wrong-runner", "", func(r *QualityReport) { r.Subject = domain.Key("other") }},
		{"wrong-log", "", func(r *QualityReport) { r.LogDigest = domain.Key("other") }},
	} {
		t.Run(v.name, func(t *testing.T) {
			report, log := sampleChecks(req)
			v.change(&report)
			got, e := report.assess(req, log)
			if got != v.want || (e != nil) != (v.want == "") {
				t.Fatal(got, e)
			}
		})
	}
}

type feedbackTurn struct {
	t    *testing.T
	text string
}

func (f feedbackTurn) Name() string { return "codex" }
func (f feedbackTurn) Run(ctx context.Context, r agent.Request) (agent.Result, error) {
	if r.Scope.Role != "implement" || !strings.Contains(r.Prompt, "prior_findings.json") || !strings.Contains(r.Prompt, f.text) || strings.Contains(r.Prompt, "internal runner detail") || r.Resume != nil {
		f.t.Fatal("incorrect input projection")
	}
	session := agent.Session{Scope: r.Scope, Provider: "codex", Thread: "fresh"}
	if e := r.Checkpoint(session); e != nil {
		return agent.Result{}, e
	}
	session.Turn = "turn"
	if e := r.Checkpoint(session); e != nil {
		return agent.Result{}, e
	}
	output, _ := json.Marshal(Fact{Summary: "Revised response", Evidence: []string{"main.go"}})
	used := int64(1)
	return agent.Result{Session: session, Output: output, Tokens: &used}, r.Validate(output)
}

func TestScopedRework(t *testing.T) {
	for _, node := range []string{"qa_execute", "review"} {
		t.Run(node, func(t *testing.T) {
			c, id := setup(t, "green")
			ctx := t.Context()
			seed, e := c.State.Load(ctx, id)
			if e != nil {
				t.Fatal(e)
			}
			seed.Item.Native = "802"
			seed.Workflow.Mode = "preview"
			cfg := AgentPolicy{Model: "stub", Effort: "low", Account: "test", RunnerDigest: domain.Key("runner"), Roles: map[string]Role{"implement": {Instruction: "Apply findings", Schema: json.RawMessage(`{"type":"object"}`)}}, Project: phase.Policy{Project: seed.Item.Project, Base: seed.Profile.Base, AllowedFiles: []string{"main.go"}}}
			cfg.Project.Target = "local"
			cfg.Project.Budget = seed.Workflow.Defaults.Budget
			cfg.Project.AllowedChecks = []string{"http"}
			seed.Profile.Policy = domain.Key(cfg)
			adm, e := c.State.Admit(ctx, seed.Item, "new", seed.Workflow, seed.Profile)
			if e != nil {
				t.Fatal(e)
			}
			c.Refresh = func(context.Context, *store.Run) error { return nil }
			criteria := []phase.Criterion{{ID: "AC1", Input: "GET /health", Environment: "local", Check: "http", Expected: "healthy"}}
			head := strings.Repeat("d", 40)
			makeCandidate := func(s *Step, sha, patch string) error {
				s.Output["candidate.patch"] = []byte(patch)
				return s.Output.JSON("candidate.json", CandidateEvidence{Base: s.Run.Profile.Base, Head: sha, Diff: domain.Hash([]byte(patch)), Files: map[string]string{"main.go": domain.Key("go", patch)}})
			}
			q := Quality{RunnerDigest: cfg.RunnerDigest, Run: func(_ context.Context, req QualityRequest) (QualityReport, []byte, error) {
				report, log := sampleChecks(req)
				if node == "qa_execute" {
					report.Cases[0].Status = "failed"
					report.Cases[0].Reason = "assertion"
					report.Exit = 1
				}
				return report, log, nil
			}}
			want := "assertion"
			if node == "review" {
				want = "return correct status"
			}
			a := &AgentExecutor{DB: c.State, Objects: c.Objects, Policy: cfg, Runtime: feedbackTurn{t, want}}
			a.Materialize = func(ctx context.Context, scope agent.Scope, raw []byte, s *Step) error {
				if node == "qa_execute" {
					return makeCandidate(s, strings.Repeat("e", 40), "fixed")
				}
				return makeCandidate(s, strings.Repeat("e", 40), "unchanged")
			}
			q.Next = stepFunc(func(ctx context.Context, s *Step) error {
				zero := int64(0)
				if s.Node.Kind == "agent" {
					s.Result.Tokens = &zero
				}
				switch s.Node.ID {
				case "spec":
					ids := []string{"AC1"}
					d := phase.Design{Project: s.Run.Item.Project, Revision: s.Run.Item.Revision, Base: s.Run.Profile.Base, Requirement: "Readiness check", Outcome: "Status signal", Risk: "low", Rollout: "Local", Rollback: "Discard", Runtime: "go", Artifact: "binary", Build: s.Run.Profile.Build, Target: "local", Staging: "local", Data: "none", Security: "Loopback", Availability: "Local", Decision: "One process", Migration: "none", Alternatives: []string{"Proxy"}, NonGoals: []string{"Deployment"}, Interfaces: []string{"GET /health"}, Criteria: criteria, Tasks: []phase.Task{{ID: "implement", Files: []string{"main.go"}, Criteria: ids}}, Budget: cfg.Project.Budget, Review: design.Model{
						Schema: design.Schema, Stateless: true, Stores: []design.Store{}, Questions: []design.Question{},
						Architecture: design.Graph{Nodes: []design.Node{{ID: "readiness", Kind: "api", Tech: "go", Label: "Readiness", Purpose: "Return the local readiness result", Boundary: "Loopback", Status: "planned", Requirements: ids, Sources: []string{"requirement"}}}, Edges: []design.Edge{}},
						Overview:     design.Overview{Summary: "A probe can check the local process.", Actors: []string{"Probe"}, Journeys: []design.Journey{{ID: "check", Actor: "Probe", Capability: "Check readiness", Input: "HTTP request", Output: "HTTP response", Requirements: ids, Nodes: []string{"readiness"}}}},
					}}
					plan, e := d.Compile(cfg.Project)
					if e != nil {
						return e
					}
					_, e = plan.WriteReview(s.Output, cfg.ReviewScope(s.Run.Item))
					return e
				case "implement":
					if s.Run.Findings != "" {
						return a.Execute(ctx, s)
					}
					return makeCandidate(s, head, "unchanged")
				case "qa_plan":
					return s.Output.JSON("qa_plan.json", criteria)
				case "review":
					s.Result.Action = "rework"
					return s.Output.JSON("review.json", phase.Review{SHA: head, Verdict: "changes_requested", Risk: "medium", Evidence: s.Run.Records["qa_execute"].Output, Findings: []phase.Finding{{Severity: "high", Path: "main.go", Line: 3, Criterion: "AC1", Detail: want}}})
				}
				return s.Output.JSON("proof.json", s.Node.ID)
			})
			c.Worker = q
			after, e := c.Advance(ctx, adm.ID, false, "")
			if e != nil || after.Wait == nil {
				t.Fatal(e)
			}
			spec := after.Records["spec"].Output
			if e = c.State.Decide(ctx, store.Decision{Run: adm.ID, Subject: after.Wait.Subject, Actor: "test:operator", Allow: true, Delivery: "grant"}); e != nil {
				t.Fatal(e)
			}
			after, e = c.Advance(ctx, adm.ID, false, node)
			if e != nil || after.Usage.Rework != 1 || !domain.Digest(after.Findings) || after.Records["implement"].State != "" {
				t.Fatal(e, after.State, after.Reason)
			}
			after, e = c.Advance(ctx, adm.ID, false, "implement")
			if node == "review" {
				if !errors.Is(e, domain.ErrStale) {
					t.Fatal("accepted unchanged patch", e)
				}
				return
			}
			if e != nil || after.Records["spec"].Output != spec || after.Records["implement"].State != "succeeded" || after.Records["qa_execute"].State != "" {
				t.Fatal(e, after.State, after.Reason)
			}
		})
	}
}
