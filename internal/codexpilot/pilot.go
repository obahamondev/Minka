//go:build linux

package codexpilot

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/obahamondev/Minka/internal/agent"
	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/engine"
	"github.com/obahamondev/Minka/internal/pilot"
	"github.com/obahamondev/Minka/internal/store"
	"github.com/obahamondev/Minka/internal/workflow"
	"github.com/obahamondev/Minka/internal/workspace"
)

// Authority is operator-owned. Confirm verifies a human decision for the
// exact digest. Open starts the approved isolated App Server with only the
// provided checkout. No credential value is returned to Minka.
type Authority interface {
	Check(context.Context, store.Profile, domain.Item, string) error
	Confirm(context.Context, store.Decision, store.Profile) error
	Seal(context.Context, agent.Scope) (agent.TurnProof, error)
	Open(context.Context, agent.Scope, *workspace.Checkout) (io.ReadWriteCloser, error)
}
type Config struct {
	WorkDir, Model, Effort, Account, WorkerDigest string
	Authority                                     Authority
	Checker                                       workspace.Checker
	Current                                       func(context.Context) (domain.Item, error)
}
type Pilot struct {
	cfg     Config
	item    domain.Item
	graph   workflow.Workflow
	profile store.Profile
	policy  engine.AgentPolicy
	control engine.Controller
}

// Connect must succeed before admission or entering any model session.
// There is intentionally no fallback to a template or a host login.
func Connect(ctx context.Context, db store.State, objects artifacts.Store, w workflow.Workflow, c Config) (*Pilot, error) {
	if db == nil || objects == nil || w.Validate() != nil || w.Mode != "pilot" || c.Current == nil || c.Authority == nil || !domain.Digest(c.WorkerDigest) || !domain.ID(c.Account) || !domain.ID(c.Model) || !slices.Contains([]string{"low", "medium", "high"}, c.Effort) {
		return nil, domain.ErrDenied
	}
	if e := workspace.Probe(ctx); e != nil {
		return nil, e
	}
	if e := c.Checker.Validate(); e != nil {
		return nil, e
	}
	if info, e := os.Lstat(c.WorkDir); e != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return nil, domain.ErrDenied
	}
	item, e := c.Current(ctx)
	if e != nil {
		return nil, e
	}
	p, e := assemble(db, objects, w, c, item)
	if e != nil {
		return nil, e
	}
	if e = c.Authority.Check(ctx, p.profile, item, c.Account); e != nil {
		return nil, e
	}
	return p, nil
}
func assemble(db store.State, objects artifacts.Store, w workflow.Workflow, c Config, item domain.Item) (*Pilot, error) {
	if _, e := Prepare(item, w); e != nil {
		return nil, e
	}
	roles, e := policy(item, w.Defaults.Budget, c)
	if e != nil {
		return nil, e
	}
	profile := store.Profile{Project: item.Project, Version: "codex-pilot-v1", Policy: domain.Key(roles), Base: engine.Base, Target: "local", Build: "go-binary", Scenario: "codex-pilot"}
	p := &Pilot{cfg: c, item: item, graph: w, profile: profile, policy: roles}
	p.control = engine.Controller{State: db, Objects: objects, Worker: p, Refresh: p.refresh}
	return p, nil
}
func (p *Pilot) refresh(ctx context.Context, r *store.Run) error {
	if r.Profile != p.profile || r.Workflow.Hash() != p.graph.Hash() || domain.Key(r.Item) != domain.Key(p.item) {
		return domain.ErrStale
	}
	item, e := p.cfg.Current(ctx)
	if e != nil {
		return e
	}
	if domain.Key(item) != domain.Key(p.item) {
		return domain.ErrStale
	}
	return p.cfg.Authority.Check(ctx, p.profile, item, p.cfg.Account)
}

// Advance resumes from the pinned item. Spec approval is always a separate
// operation. A new policy cannot adopt a prior run with the same revision.
func (p *Pilot) Advance(ctx context.Context) (*store.Run, error) {
	a, e := p.control.State.Admit(ctx, p.item, domain.Key(p.item), p.graph, p.profile)
	if e != nil {
		return nil, e
	}
	if a.Stale || a.ID != domain.Key(p.item.Ref.Key(), domain.Key(p.graph, p.profile, p.item)) {
		return nil, domain.ErrStale
	}
	return p.control.Advance(ctx, a.ID, false, "")
}
func (p *Pilot) Decide(ctx context.Context, d store.Decision) error {
	r, e := p.control.State.Load(ctx, d.Run)
	if e != nil {
		return e
	}
	if r.Wait == nil || r.Wait.Node != "spec_gate" || d.Subject != r.Wait.Subject || d.Actor == "fixture" || !domain.ID(d.Actor) || !domain.ID(d.Delivery) {
		return domain.ErrStale
	}
	if e = p.refresh(ctx, r); e != nil {
		return e
	}
	in, e := p.control.Read(ctx, r)
	if e != nil {
		return e
	}
	if d.Allow {
		if e = p.policy.CheckSpec(r, in["spec"], false); e != nil {
			return e
		}
	}
	if e = p.cfg.Authority.Confirm(ctx, d, p.profile); e != nil {
		return e
	}
	return p.control.State.Decide(ctx, d)
}

type Provenance struct {
	Proof                      agent.TurnProof
	Worker, Checker, Toolchain string
}

type session struct {
	p        *Pilot
	step     *engine.Step
	checkout *workspace.Checkout
	scope    agent.Scope
}

func (s *session) Open(ctx context.Context, scope agent.Scope) (io.ReadWriteCloser, error) {
	if s.checkout != nil || scope.Run != s.step.Run.ID || scope.Policy != s.p.profile.Policy || scope.Account != s.p.cfg.Account || scope.Input != s.step.Input || scope.Role != s.step.Node.ID || scope.Epoch != s.step.Epoch {
		return nil, domain.ErrDenied
	}
	if e := workspace.Probe(ctx); e != nil {
		return nil, e
	}
	if e := s.p.refresh(ctx, s.step.Run); e != nil {
		return nil, e
	}
	c, e := workspace.Prepare(s.p.cfg.WorkDir, scope, map[string][]byte{"go.mod": []byte(pilot.Module)}, []string{"go.mod"})
	if e != nil {
		return nil, e
	}
	s.checkout = c
	s.scope = scope
	if e = s.p.control.State.ValidateLease(ctx, s.step.Lease); e != nil {
		return nil, e
	}
	return s.p.cfg.Authority.Open(ctx, scope, c)
}
func (s *session) changes(ctx context.Context) (map[string][]byte, error) {
	if s.checkout == nil {
		return nil, domain.ErrDenied
	}
	proof, e := s.p.cfg.Authority.Seal(ctx, s.scope)
	if e != nil {
		return nil, domain.ErrUnknown
	}
	var observed agent.Session
	if s.step.Output.Decode("session.json", &observed) != nil || observed.Scope != s.scope || !proof.Matches(observed) {
		return nil, domain.ErrCorrupt
	}
	evidence := Provenance{Proof: proof, Worker: s.p.cfg.WorkerDigest, Checker: s.p.cfg.Checker.ImageDigest, Toolchain: s.p.cfg.Checker.Toolchain}
	if e = s.step.Output.JSON("provenance.json", evidence); e != nil {
		return nil, e
	}
	return s.checkout.Changes([]string{"main.go"})
}

type channel interface {
	agent.Launcher
	changes(context.Context) (map[string][]byte, error)
}

func (p *Pilot) executeRole(ctx context.Context, s *engine.Step, link channel) error {
	worker := engine.AgentExecutor{DB: p.control.State, Runtime: agent.Codex{Launcher: link}, Policy: p.policy}
	worker.Materialize = func(ctx context.Context, scope agent.Scope, raw []byte, step *engine.Step) error {
		var v engine.Fact
		if !exact(raw, &v) || len(v.Evidence) == 0 || strings.TrimSpace(v.Summary) == "" {
			return domain.ErrInvalid
		}
		changes, e := link.changes(ctx)
		if e != nil {
			return e
		}
		if e = validateSpec(p.item, p.graph.Defaults.Budget, s.Inputs["spec"]["architecture.json"]); e != nil {
			return e
		}
		name := "snapshot-" + domain.Key(scope)[7:]
		c, patch, e := pilot.Record(ctx, filepath.Join(p.cfg.WorkDir, name), p.item.Ref.Key(), changes)
		if e != nil {
			return e
		}
		if c.Base != p.profile.Base {
			return domain.ErrStale
		}
		step.Output["main.go"] = changes["main.go"]
		step.Output["candidate.patch"] = patch
		return step.Output.JSON("candidate.json", c)
	}
	if e := worker.Execute(ctx, s); e != nil {
		return e
	}
	if s.Result.Action != "ok" {
		return nil
	}
	if s.Node.ID == "spec" {
		if changes, e := link.changes(ctx); e != nil || len(changes) != 0 {
			return domain.ErrDenied
		}
		return validateSpec(p.item, p.graph.Defaults.Budget, s.Output["architecture.json"])
	}
	return nil
}
func (p *Pilot) Execute(ctx context.Context, s *engine.Step) error {
	if s.Run.Profile != p.profile || s.Run.Workflow.Mode != "pilot" || domain.Key(s.Run.Item) != domain.Key(p.item) {
		return domain.ErrDenied
	}
	switch s.Node.ID {
	case "intake":
		return s.Output.JSON("work-item.json", s.Run.Item)
	case "triage":
		return s.Output.JSON("triage.json", triage(p.item, s.Run.Records["intake"].Output))
	case "spec", "implement":
		return p.executeRole(ctx, s, &session{p: p, step: s})
	case "qa_plan":
		tests, e := pilot.ContractTests(p.item)
		if e != nil {
			return e
		}
		s.Output["acceptance_test.go"] = tests
		checks, e := pilot.Contract(p.item)
		if e != nil {
			return e
		}
		return s.Output.JSON("qa_plan.json", criteria(checks))
	case "local_build", "qa_execute":
		return p.check(ctx, s)
	}
	return domain.ErrDenied
}
func (p *Pilot) check(ctx context.Context, s *engine.Step) error {
	b := s.Inputs["implement"]
	src := b["main.go"]
	var c pilot.Candidate
	if b.Decode("candidate.json", &c) != nil || !domain.SHA(c.Head) || c.Base != p.profile.Base || c.Base == c.Head || len(c.Files) != 1 || c.Files["main.go"] != domain.Hash(src) || domain.Hash(b["candidate.patch"]) != c.Diff {
		return domain.ErrCorrupt
	}
	req := workspace.Check{Node: s.Node.ID, Run: s.Run.ID, Epoch: s.Epoch, Input: s.Input, Policy: p.profile.Policy, Head: c.Head, Source: c.Files["main.go"]}
	var tests []byte
	if req.Node == "qa_execute" {
		var build workspace.Evidence
		if s.Inputs["local_build"].Decode("build.json", &build) != nil || build.Report.SHA != c.Head || build.Report.Exit != 0 || !domain.Digest(build.Binary) || build.Report.LogDigest != domain.Hash(s.Inputs["local_build"]["build.log"]) {
			return domain.ErrCorrupt
		}
		trusted, e := pilot.ContractTests(p.item)
		if e != nil {
			return e
		}
		tests = s.Inputs["qa_plan"]["acceptance_test.go"]
		if !slices.Equal(tests, trusted) {
			return domain.ErrCorrupt
		}
		req.Tests = domain.Hash(trusted)
	}
	result, e := p.cfg.Checker.Run(ctx, req, src, tests)
	if e != nil && (result.Report.SHA == "" || errors.Is(e, context.Canceled) || errors.Is(e, context.DeadlineExceeded)) {
		return e
	}
	if result.Report.SHA != c.Head || result.Report.LogDigest != domain.Hash(result.Log) || !domain.Digest(result.Report.CommandHash) {
		return domain.ErrCorrupt
	}
	if e != nil || result.Report.Exit != 0 {
		s.Result.Action = "blocked"
		s.Result.Reason = "local_check_failed"
	}
	if req.Node == "local_build" {
		if e == nil && !domain.Digest(result.Binary) {
			return domain.ErrCorrupt
		}
		s.Output["build.log"] = result.Log
		result.Log = nil
		return s.Output.JSON("build.json", result)
	}
	s.Output["test.log"] = result.Log
	if e == nil {
		contract, e := pilot.Contract(p.item)
		if e != nil {
			return e
		}
		result.Report.Passed, e = pilot.VerifyResults(result.Log, contract)
		if e != nil {
			return e
		}
	}
	return s.Output.JSON("qa_results.json", result.Report)
}
