//go:build linux

package codexpilot

import (
	"bytes"
	"context"
	"fmt"

	"github.com/obahamondev/Minka/internal/agent"
	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/engine"
	"github.com/obahamondev/Minka/internal/phase"
	"github.com/obahamondev/Minka/internal/pilot"
	"github.com/obahamondev/Minka/internal/store"
	"github.com/obahamondev/Minka/internal/workspace"
)

// Receipt is a redacted view of an installation's evidence. It never
// serializes the ticket, login alias, raw IDs, model messages or files.
type Receipt struct {
	Basis                                string
	Run, Request, Policy, Spec, Approval string
	Model, Effort, Worker, Checker       string
	Architect, Developer                 agent.TurnProof
	Candidate                            pilot.Candidate
	Binary, Tests                        string
	Build, QA                            pilot.Receipt
	Tokens                               int64
}

// Inspect is strictly offline. A signed-out handshake, test peer, pending
// run, unrelated grant or local template does not qualify.
func Inspect(ctx context.Context, db *store.DB, objects artifacts.Store, id, pin string) (Receipt, error) {
	var empty Receipt
	if db == nil || objects == nil || !domain.Digest(id) || pin != "" && !domain.Digest(pin) {
		return empty, domain.ErrInvalid
	}
	r, e := db.Load(ctx, id)
	if e != nil {
		return empty, e
	}
	if r.Workflow.Mode != "pilot" || r.Profile.Scenario != "codex-pilot" || r.Profile.Version != "codex-pilot-v1" || r.Profile.Target != "local" || r.Profile.Build != "go-binary" || r.Profile.Base != engine.Base {
		return empty, domain.ErrDenied
	}
	req, e := Prepare(r.Item, r.Workflow)
	if e != nil {
		return empty, e
	}
	if pin != "" && pin != req.Digest() {
		return empty, domain.ErrStale
	}
	if r.State != "pilot_verified" {
		return empty, domain.ErrWait
	}
	a, e := db.Audit(ctx, id, objects)
	if e != nil {
		return empty, e
	}
	if a.Version != r.Version || a.PendingEffects != 0 || a.UnsettledCosts != 0 || a.UncertainNotices != 0 || a.Manifests != 7 || a.Attempts != 7 {
		return empty, domain.ErrCorrupt
	}
	controller := engine.Controller{State: db, Objects: objects}
	inputs, e := controller.Read(ctx, r)
	if e != nil {
		return empty, e
	}
	return inspect(ctx, db, r, req, inputs)
}
func inspect(ctx context.Context, db store.Sessions, r *store.Run, req Request, in engine.Inputs) (Receipt, error) {
	var empty Receipt
	bad := func(step string) (Receipt, error) { return empty, fmt.Errorf("pilot %s: %w", step, domain.ErrCorrupt) }
	if r.State != "pilot_verified" || r.Wait != nil || r.Active != "" || len(r.Records) != 8 || r.Usage.Turns != 2 || r.Usage.Attempts != 2 || r.Usage.Tokens == nil || r.Usage.QuotaStopped || r.Usage.Unknown || r.Usage.SpentMicros != 0 || r.Usage.ReservedMicros != 0 {
		return bad("state")
	}
	for _, n := range r.Nodes() {
		rec := r.Records[n.ID]
		if rec.State != "succeeded" || !domain.Digest(rec.Output) || rec.Input != r.Input(n) {
			return bad(n.ID)
		}
	}
	var ticket domain.Item
	var t phase.Triage
	if in["intake"].Decode("work-item.json", &ticket) != nil || domain.Key(ticket) != req.Ticket || in["triage"].Decode("triage.json", &t) != nil || domain.Key(t) != domain.Key(triage(ticket, r.Records["intake"].Output)) {
		return bad("intake")
	}
	gate := r.Records["spec_gate"].Approval
	if gate == nil || !domain.Digest(gate.Subject) || !domain.Digest(gate.Evidence) || gate.Subject != r.Records["spec_gate"].Output {
		return bad("approval")
	}
	result := Receipt{Basis: "supervisor-and-controller.v1", Run: r.ID, Request: req.Digest(), Policy: r.Profile.Policy, Approval: gate.Subject, Spec: r.Records["spec"].Output, Tests: req.TestSource, Tokens: *r.Usage.Tokens}
	var cfg Config
	for _, n := range r.Nodes() {
		if n.Kind != "agent" {
			continue
		}
		rec, b := r.Records[n.ID], in[n.ID]
		checkpoint, e := db.Session(ctx, store.Lease{Run: r, Node: n, Input: rec.Input, Epoch: rec.Epoch})
		if e != nil {
			return empty, e
		}
		var s agent.Session
		var env Provenance
		if checkpoint == nil || b.Decode("session.json", &s) != nil || domain.Key(s) != domain.Key(*checkpoint) || b.Decode("provenance.json", &env) != nil || !env.Proof.Matches(s) || !domain.Digest(env.Worker) || !domain.Digest(env.Checker) || env.Worker == env.Checker || !domain.ID(env.Toolchain) {
			return bad(n.ID + " checkpoint")
		}
		expected := agent.Scope{Run: r.ID, Role: n.ID, Input: rec.Input, Epoch: rec.Epoch, Workspace: domain.Key(r.ID, n.ID, rec.Epoch), Policy: r.Profile.Policy, Model: s.Scope.Model, Effort: s.Scope.Effort, Account: s.Scope.Account}
		if expected != s.Scope || env.Proof.Tokens > *req.Budget.Tokens {
			return bad("scope")
		}
		if n.ID == "spec" {
			result.Model, result.Effort, result.Worker, result.Checker, result.Architect = s.Scope.Model, s.Scope.Effort, env.Worker, env.Checker, env.Proof
			cfg = Config{Model: s.Scope.Model, Effort: s.Scope.Effort, Account: s.Scope.Account, WorkerDigest: env.Worker, Checker: workspace.Checker{ImageDigest: env.Checker, Toolchain: env.Toolchain}}
			if agent.AnswerDigest(b["architecture.json"]) != env.Proof.Output {
				return bad("architecture")
			}
		} else {
			if n.ID != "implement" || s.Scope.Model != cfg.Model || s.Scope.Effort != cfg.Effort || s.Scope.Account != cfg.Account || env.Worker != cfg.WorkerDigest || env.Checker != cfg.Checker.ImageDigest || env.Toolchain != cfg.Checker.Toolchain || agent.AnswerDigest(b["implementation.json"]) != env.Proof.Output {
				return bad("developer")
			}
			result.Developer = env.Proof
		}
	}
	if result.Architect.Thread == result.Developer.Thread || result.Architect.Turn == result.Developer.Turn || result.Architect.Tokens+result.Developer.Tokens != result.Tokens || result.Tokens > *req.Budget.Tokens {
		return bad("usage")
	}
	roles, e := policy(ticket, req.Budget, cfg)
	if e != nil || domain.Key(roles) != r.Profile.Policy {
		return bad("policy")
	}
	b := in["spec"]
	var d phase.Design
	if validateSpec(ticket, req.Budget, b["architecture.json"]) != nil || b.Decode("architecture.json", &d) != nil {
		return bad("spec")
	}
	plan, e := d.Compile(roles.Project)
	expected := artifacts.Bundle{}
	_, renderErr := plan.WriteReview(expected, roles.ReviewScope(ticket))
	if e != nil || renderErr != nil {
		return bad("design")
	}
	for name, raw := range expected {
		if !bytes.Equal(raw, b[name]) {
			return bad("design files")
		}
	}
	if e = verifyChecks(r, req, in, cfg, &result); e != nil {
		return bad("build or QA")
	}
	return result, nil
}

func verifyChecks(r *store.Run, req Request, in engine.Inputs, cfg Config, proof *Receipt) error {
	dev := in["implement"]
	var fact engine.Fact
	c := &proof.Candidate
	source, patch := dev["main.go"], dev["candidate.patch"]
	if dev.Decode("candidate.json", c) != nil || c.Base != req.Base || !domain.SHA(c.Head) || c.Head == c.Base || len(c.Files) != 1 || c.Files["main.go"] != domain.Hash(source) || len(patch) == 0 || domain.Hash(patch) != c.Diff || !exact(dev["implementation.json"], &fact) || len(fact.Evidence) == 0 {
		return domain.ErrCorrupt
	}
	var build workspace.Evidence
	local := in["local_build"]
	qa := in["qa_execute"]
	if local.Decode("build.json", &build) != nil || !domain.Digest(build.Binary) || len(build.Log) != 0 || qa.Decode("qa_results.json", &proof.QA) != nil {
		return domain.ErrCorrupt
	}
	proof.Build, proof.Binary = build.Report, build.Binary
	plan := in["qa_plan"]
	tests := plan["acceptance_test.go"]
	var checks []phase.Criterion
	if domain.Hash(tests) != req.TestSource || plan.Decode("qa_plan.json", &checks) != nil || domain.Key(checks) != domain.Key(criteria(req.Criteria)) {
		return domain.ErrCorrupt
	}
	for _, node := range []string{"local_build", "qa_execute"} {
		rec := r.Records[node]
		check := workspace.Check{Node: node, Run: r.ID, Epoch: rec.Epoch, Input: rec.Input, Policy: r.Profile.Policy, Head: c.Head, Source: c.Files["main.go"]}
		log, receipt := local["build.log"], proof.Build
		var testSource []byte
		if node == "qa_execute" {
			log, receipt, testSource, check.Tests = qa["test.log"], proof.QA, tests, req.TestSource
			passed, e := pilot.VerifyResults(log, req.Criteria)
			if e != nil || passed != receipt.Passed {
				return domain.ErrCorrupt
			}
		}
		if !check.Matches(receipt, cfg.Checker.ImageDigest, cfg.Checker.Toolchain, source, testSource, log) {
			return domain.ErrCorrupt
		}
	}
	return nil
}
