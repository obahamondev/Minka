package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/phase"
	"github.com/obahamondev/Minka/internal/pilot"
	"github.com/obahamondev/Minka/internal/release"
	"github.com/obahamondev/Minka/internal/store"
)

const Base = "18aa8b079a5f5f251788b77a7f87091be63d31f0"

var Scenarios = []string{"green", "investigate", "needs_input", "split", "duplicate", "reject", "qa-red-once", "qa-red", "ci-red", "ci-wait", "review-changes", "quota", "unknown-deploy", "smoke-fail", "registry-denied"}

func FixtureProfile(project, scenario string) store.Profile {
	return store.Profile{Project: project, Version: "pilot-v1", Policy: domain.Key("fixture-only-v1"), Base: Base, Target: "local", Build: "go-binary", Scenario: scenario}
}

type Fixture struct {
	State   *store.DB
	Objects artifacts.Store
	WorkDir string
}

func (f *Fixture) Execute(ctx context.Context, s *Step) error {
	r := s.Run
	scenario := r.Profile.Scenario
	if r.Workflow.Mode != "fixture" || !slices.Contains(Scenarios, scenario) || r.Profile != FixtureProfile(r.Item.Project, scenario) {
		return domain.ErrDenied
	}
	if s.Node.Kind == "agent" {
		zero := int64(0)
		s.Result.Tokens = &zero
		if scenario == "quota" {
			s.Result.Quota = true
			s.Result.Action = "blocked"
			return nil
		}
		// Each fixture role gets a distinct, non-provider session identifier.
		if e := s.Output.JSON("session.json", map[string]string{"runtime": "template", "role": s.Node.ID, "session": domain.Key(r.ID, s.Node.ID, s.Epoch), "input": s.Input}); e != nil {
			return e
		}
	}
	switch s.Node.ID {
	case "intake":
		return s.Output.JSON("work-item.json", r.Item)
	case "triage":
		return triage(s)
	case "investigate":
		return s.Output.JSON("report.json", map[string]string{"base": r.Profile.Base, "evidence": r.Records["intake"].Output, "proposal": "Review the readiness contract before implementation"})
	case "split":
		return f.split(ctx, s)
	case "spec":
		item := r.Item
		item.BlockedBy = nil // dependencies were checked on claim
		p, e := pilot.Specify(item, r.Workflow.Defaults.Budget)
		if e != nil {
			return e
		}
		if e = p.Validate(); e != nil {
			return e
		}
		s.Output["spec.md"] = []byte(p.Markdown)
		for name, v := range map[string]any{"architecture.json": p.Architecture, "acceptance.json": p.Acceptance, "delivery-plan.json": p} {
			if e = s.Output.JSON(name, v); e != nil {
				return e
			}
		}
		return nil
	}
	var p pilot.Plan
	if e := s.Inputs["spec"].Decode("delivery-plan.json", &p); e != nil {
		return e
	}
	if e := p.Validate(); e != nil || p.Ticket != r.Item.Ref.Key() || p.Revision != r.Item.Revision {
		return domain.ErrCorrupt
	}
	if s.Node.ID == "implement" || s.Node.ID == "qa_execute" || s.Node.ID == "build" {
		return f.local(ctx, s, p)
	}
	var c pilot.Candidate
	if e := s.Inputs["implement"].Decode("candidate.json", &c); e != nil || !domain.SHA(c.Head) || c.Base != r.Profile.Base {
		return domain.ErrCorrupt
	}
	switch s.Node.ID {
	case "qa_plan":
		tests, e := pilot.Tests(p)
		if e != nil {
			return e
		}
		s.Output["acceptance_test.go"] = tests
		return s.Output.JSON("qa_plan.json", p.Acceptance)
	case "review":
		var qa pilot.Receipt
		if e := s.Inputs["qa_execute"].Decode("qa_results.json", &qa); e != nil || qa.Exit != 0 || qa.Passed != len(p.Acceptance) || qa.SHA != c.Head || qa.LogDigest != domain.Hash(s.Inputs["qa_execute"]["test.log"]) {
			return domain.ErrDenied
		}
		review := phase.Review{Verdict: "pass", Risk: "low", SHA: c.Head, Evidence: r.Records["qa_execute"].Output}
		if scenario == "review-changes" && r.Usage.Rework == 0 {
			review.Verdict = "changes_requested"
			review.Findings = []phase.Finding{{Severity: "medium", Path: "main.go", Line: 1, Criterion: "AC-01", Detail: "Require explicit response metadata"}}
			s.Result.Action = "rework"
			s.Result.Reason = "review_changes"
		}
		if e := review.Validate(c.Head, r.Records["qa_execute"].Output); e != nil {
			return e
		}
		return s.Output.JSON("review.json", review)
	case "ci", "post_merge_ci":
		if s.Node.ID == "ci" && scenario == "ci-wait" && r.Records["ci"].Tries == 1 {
			s.Result.Action = "event"
			s.Result.Reason = "fixture-ci"
			return nil
		}
		status := "passed"
		if scenario == "ci-red" {
			status = "failed"
			s.Result.Action = "blocked"
			s.Result.Reason = "failed_ci"
		}
		if s.Node.ID == "post_merge_ci" && string(s.Inputs["merge"]["release.sha"]) != c.Head {
			return domain.ErrStale
		}
		return s.Output.JSON("checks.json", []release.Check{{ID: "fixture-ci", Source: c.Head, Status: status, Proof: r.Records["qa_execute"].Output, At: time.Now().Unix()}})
	case "merge":
		var checks []release.Check
		if e := s.Inputs["ci"].Decode("checks.json", &checks); e != nil {
			return e
		}
		if e := release.CheckSet([]string{"fixture-ci"}, c.Head, checks); e != nil {
			return e
		}
		// Fast-forward fixture: no remote branch is touched.
		s.Output["release.sha"] = []byte(c.Head)
		return nil
	case "staging", "verify_staging":
		return f.stage(ctx, s, c)
	}
	return domain.ErrDenied
}
func triage(s *Step) error {
	item := s.Run.Item
	route := "implement"
	scenario := s.Run.Profile.Scenario
	if slices.Contains([]string{"investigate", "split", "duplicate", "reject", "needs_input"}, scenario) {
		route = scenario
	}
	t := phase.Triage{Route: route, Type: "feature", Priority: "P2", Risk: "low", Estimate: "small", Scope: []string{item.Title}, Evidence: []string{item.Ref.Key(), s.Run.Profile.Base}, Excluded: []string{"cloud resources"}}
	if route == "duplicate" {
		t.Duplicate = "sample:original"
	}
	if route == "split" {
		t.Children = []phase.Child{{ID: "handler", Summary: "Implement readiness"}, {ID: "verify", Summary: "Verify readiness", Needs: []string{"handler"}}}
	}
	next, e := t.RouteFor(item)
	if e != nil {
		return e
	}
	if next == "needs_input" {
		s.Result.Action = "blocked"
		s.Result.Reason = "needs_input"
	} else if next != "implement" {
		s.Result.Action = next
	}
	t.Priority = t.EffectivePriority(item)
	return s.Output.JSON("triage.json", t)
}
func (f *Fixture) split(ctx context.Context, s *Step) error {
	var t phase.Triage
	if e := s.Inputs["triage"].Decode("triage.json", &t); e != nil || t.Validate() != nil || t.Route != "split" {
		return domain.ErrInvalid
	}
	children := map[string]string{}
	for _, c := range t.Children {
		children[c.ID] = domain.Key(s.Run.ID, c.ID)
	}
	raw, e := json.Marshal(children)
	if e != nil {
		return e
	}
	digest, e := f.State.BeginOperation(ctx, s.Lease, domain.Hash(raw))
	if e != nil {
		return e
	}
	if digest == "" {
		digest, e = f.Objects.Put(ctx, raw)
		if e != nil {
			return e
		}
		if e = f.State.Confirm(ctx, s.Lease, digest); e != nil {
			return e
		}
	}
	if domain.Hash(raw) != digest {
		return domain.ErrCorrupt
	}
	s.Output["children.json"] = raw
	return nil
}
func (f *Fixture) local(ctx context.Context, s *Step, p pilot.Plan) error {
	r := s.Run
	scenario := r.Profile.Scenario
	generated := p
	generated.NoStore = r.Usage.Rework > 0
	generated.Acceptance = slices.Clone(p.Acceptance)
	if scenario == "qa-red" || scenario == "qa-red-once" && r.Usage.Rework == 0 {
		generated.Acceptance[0].Status = "broken"
	}
	parent, e := os.MkdirTemp(f.WorkDir, "stage-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(parent)
	runner, e := pilot.New(filepath.Join(parent, "source"))
	if e != nil {
		return e
	}
	c, e := runner.Generate(ctx, generated)
	if e != nil {
		return e
	}
	if c.Base != r.Profile.Base {
		return domain.ErrStale
	}
	read := func(name string) error {
		data, e := os.ReadFile(filepath.Join(runner.Dir, name))
		if e == nil {
			s.Output[name] = data
		}
		return e
	}
	if s.Node.ID == "implement" {
		for _, name := range []string{"main.go", "candidate.patch", "candidate.json", "go.mod"} {
			if e = read(name); e != nil {
				return e
			}
		}
		if e = phase.ValidateDiff(map[string][]byte{"main.go": s.Output["main.go"]}, []string{"main.go"}); e != nil {
			return e
		}
		return s.Output.JSON("implementation.json", map[string]string{"spec": r.Records["spec"].Output, "branch": "candidate/" + p.Ticket[7:23], "prior_findings": r.Findings, "source": c.Head})
	}
	// Reconstruct only the controller's fixed template in a fresh directory.
	// Stored bytes, including previous workspaces, are never executed.
	var approved pilot.Candidate
	if e = s.Inputs["implement"].Decode("candidate.json", &approved); e != nil || domain.Key(approved) != domain.Key(c) || domain.Hash(s.Inputs["implement"]["main.go"]) != c.Files["main.go"] {
		return domain.ErrStale
	}
	if s.Node.ID == "qa_execute" {
		tests, e := pilot.Tests(p)
		if e != nil || !bytes.Equal(tests, s.Inputs["qa_plan"]["acceptance_test.go"]) {
			return domain.ErrCorrupt
		}
		receipt, runErr := runner.TestAgainst(ctx, generated, p, c)
		if e = read("test.log"); e != nil {
			return e
		}
		if runErr != nil {
			if receipt.Exit != 1 || !bytes.Contains(s.Output["test.log"], []byte(`"Action":"fail"`)) {
				return runErr
			}
			s.Result.Action = "rework"
			s.Result.Reason = "failed_qa"
		}
		return s.Output.JSON("qa_results.json", receipt)
	}
	if scenario == "registry-denied" {
		return domain.ErrDenied
	}
	var checks []release.Check
	if e = s.Inputs["post_merge_ci"].Decode("checks.json", &checks); e != nil {
		return e
	}
	if e = release.CheckSet([]string{"fixture-ci"}, c.Head, checks); e != nil {
		return e
	}
	if string(s.Inputs["merge"]["release.sha"]) != c.Head {
		return domain.ErrStale
	}
	receipt, digest, e := runner.Build(ctx, generated, c)
	if e != nil {
		return e
	}
	if e = read("service"); e != nil {
		return e
	}
	if domain.Hash(s.Output["service"]) != digest {
		return domain.ErrCorrupt
	}
	if e = read("build.log"); e != nil {
		return e
	}
	if e = s.Output.JSON("build.json", receipt); e != nil {
		return e
	}
	a := release.Artifact{Type: "binary", Source: c.Head, BuildRun: s.Key(), Digest: digest, RegistryRef: "local@" + digest, BuildProfile: domain.Key(r.Profile.Build), Provenance: domain.Key(receipt), Scan: "not_applicable", Checks: checks}
	if e = a.Validate(c.Head, domain.Key(r.Profile.Build), []string{"fixture-ci"}); e != nil {
		return e
	}
	return s.Output.JSON("artifact.json", a)
}
func (f *Fixture) stage(ctx context.Context, s *Step, c pilot.Candidate) error {
	var a release.Artifact
	if e := s.Inputs["build"].Decode("artifact.json", &a); e != nil || domain.Hash(s.Inputs["build"]["service"]) != a.Digest {
		return domain.ErrCorrupt
	}
	p := s.Run.Profile
	plan, e := release.NewPlan(a, release.Profile{Project: p.Project, Version: p.Version, Target: "fixture", Environment: "staging", Policy: p.Policy, BuildProfile: domain.Key(p.Build), Registry: "local", Required: []string{"fixture-ci"}}, c.Head)
	if e != nil {
		return e
	}
	if s.Node.ID == "staging" {
		intent := domain.Key(plan)
		receipt, e := f.State.BeginOperation(ctx, s.Lease, intent)
		if e != nil {
			return e
		}
		if receipt == "" {
			v := release.Receipt{ID: s.Key(), Release: plan.Release, Environment: "staging", Source: c.Head, Digest: a.Digest, Profile: plan.Profile.Hash(), Revision: c.Head, At: s.Run.Created}
			raw, e := json.Marshal(v)
			if e != nil {
				return e
			}
			receipt, e = f.Objects.Put(ctx, raw)
			if e != nil {
				return e
			}
			if p.Scenario == "unknown-deploy" {
				// Simulate timeout after committing the external fixture receipt.
				if e = f.record(ctx, s.Key(), receipt); e != nil {
					return e
				}
				s.Result.Action = "reconcile"
				s.Result.Reason = "unknown_effect"
				return nil
			}
			if e = f.State.Confirm(ctx, s.Lease, receipt); e != nil {
				return e
			}
		}
		raw, e := f.Objects.Get(ctx, receipt)
		if e != nil {
			return e
		}
		var v release.Receipt
		if domain.Strict(raw, &v) != nil || !v.Match(plan) {
			return domain.ErrStale
		}
		s.Output["staging.json"] = raw
		return nil
	}
	var v release.Receipt
	if e = s.Inputs["staging"].Decode("staging.json", &v); e != nil {
		return e
	}
	evidence := release.Evidence{Receipt: v, LiveSource: c.Head, LiveDigest: a.Digest, Ready: true, Healthy: true, Smoke: p.Scenario != "smoke-fail", Observed: time.Now().Unix()}
	if !evidence.Valid(plan) {
		s.Result.Action = "blocked"
		s.Result.Reason = "smoke_failed"
	}
	return s.Output.JSON("fixture-verification.json", evidence)
}
func (f *Fixture) record(ctx context.Context, key, receipt string) error {
	file, e := os.OpenFile(filepath.Join(f.WorkDir, "effect-"+key[7:]), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	defer file.Close()
	if _, e = fmt.Fprint(file, receipt); e != nil {
		return e
	}
	return file.Sync()
}
func (f *Fixture) Inspect(ctx context.Context, id string) error {
	p, e := f.State.Pending(ctx, id)
	if e != nil {
		return e
	}
	r, e := f.State.Load(ctx, id)
	if e != nil {
		return e
	}
	if !domain.Digest(p.Key) || r.Workflow.Mode != "fixture" || p.Node != "staging" {
		return domain.ErrDenied
	}
	b, e := os.ReadFile(filepath.Join(f.WorkDir, "effect-"+p.Key[7:]))
	if e != nil {
		return domain.ErrUnknown
	}
	raw, e := f.Objects.Get(ctx, string(b))
	if e != nil {
		return e
	}
	var v release.Receipt
	if domain.Strict(raw, &v) != nil || v.ID != p.Key {
		return domain.ErrStale
	}
	return f.State.Resolve(ctx, p, string(b))
}
