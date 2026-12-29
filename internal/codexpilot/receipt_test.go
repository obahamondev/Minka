//go:build linux

package codexpilot

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/obahamondev/Minka/internal/agent"
	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/engine"
	"github.com/obahamondev/Minka/internal/pilot"
	"github.com/obahamondev/Minka/internal/store"
	"github.com/obahamondev/Minka/internal/workspace"
	"strings"
	"testing"
)

// Synthetic data only. No turns, candidate execution or database receipts.
type checkpoints map[string]agent.Session

func (c checkpoints) Session(_ context.Context, l store.Lease) (*agent.Session, error) {
	s := c[l.Node.ID]
	return &s, nil
}
func (checkpoints) SaveSession(context.Context, store.Lease, agent.Session) error {
	panic("inspection mutated state")
}
func TestReceiptBoundary(t *testing.T) {
	f, item := setup(t)
	p := f.p
	cfg := p.cfg
	cfg.Checker.ImageDigest = domain.Key("test-root")
	cfg.Checker.Toolchain = "go1.26.12"
	req, e := Prepare(*item, p.graph)
	if e != nil {
		t.Fatal(e)
	}
	roles, e := policy(*item, req.Budget, cfg)
	if e != nil {
		t.Fatal(e)
	}
	total := int64(12)
	r := &store.Run{State: "pilot_verified", Workflow: p.graph, Profile: p.profile, Records: map[string]store.Record{}, ID: domain.Key("data-only"), Pin: domain.Key("binding"), Usage: domain.Usage{Attempts: 2, Turns: 2, Tokens: &total}}
	r.Profile.Policy = domain.Key(roles)
	in := engine.Inputs{}
	for i, n := range r.Nodes() {
		b := store.Record{Epoch: int64(i + 1), Input: r.Input(n), Output: domain.Key("artifact", i), State: "succeeded"}
		if n.Kind == "wait" {
			b.Approval = &store.Wait{Subject: b.Output, Evidence: domain.Key("evidence")}
		}
		r.Records[n.ID] = b
		in[n.ID] = artifacts.Bundle{}
	}
	put := func(node, file string, v any) {
		t.Helper()
		if e := in[node].JSON(file, v); e != nil {
			t.Fatal(e)
		}
	}
	put("intake", "work-item.json", item)
	put("triage", "triage.json", triage(*item, r.Records["intake"].Output))
	plan, e := f.design.Compile(roles.Project)
	_, renderErr := plan.WriteReview(in["spec"], roles.ReviewScope(*item))
	if e != nil || renderErr != nil {
		t.Fatal("design", e)
	}
	put("implement", "implementation.json", engine.Fact{Summary: "private detail", Evidence: []string{"main.go"}})
	records := checkpoints{}
	for node, file := range map[string]string{"spec": "architecture.json", "implement": "implementation.json"} {
		rec := r.Records[node]
		sc := agent.Scope{Run: r.ID, Role: node, Epoch: rec.Epoch, Workspace: domain.Key(r.ID, node, rec.Epoch), Input: rec.Input, Model: cfg.Model, Effort: cfg.Effort, Account: cfg.Account, Policy: r.Profile.Policy}
		n := int64(6)
		m := agent.Metrics{Access: agent.Preflight{Initialized: true, ChatGPT: true, ModelAndEffort: true, IncludedUsage: true}, Cumulative: &agent.UsageSnapshot{TotalTokens: &n}, Server: domain.Key("test-agent"), Output: agent.AnswerDigest(in[node][file])}
		s := agent.Session{Provider: "codex", Scope: sc, Thread: "private-thread-" + node, Turn: "private-turn-" + node, Total: &n, Metrics: &m}
		records[node] = s
		put(node, "session.json", s)
		proof := agent.TurnProof{Scope: domain.Key(sc), Thread: domain.Key("thread", s.Thread), Turn: domain.Key("turn", s.Turn), Server: m.Server, Output: m.Output, Tokens: n}
		put(node, "provenance.json", Provenance{Proof: proof, Worker: cfg.WorkerDigest, Checker: cfg.Checker.ImageDigest, Toolchain: cfg.Checker.Toolchain})
	}
	src, patch := []byte("package main"), []byte("data-only difference")
	in["implement"]["main.go"] = src
	in["implement"]["candidate.patch"] = patch
	c := pilot.Candidate{Base: req.Base, Head: strings.Repeat("b", 40), Diff: domain.Hash(patch), Files: map[string]string{"main.go": domain.Hash(src)}}
	put("implement", "candidate.json", c)
	in["qa_plan"]["acceptance_test.go"], e = pilot.ContractTests(*item)
	if e != nil {
		t.Fatal(e)
	}
	put("qa_plan", "qa_plan.json", criteria(req.Criteria))
	for _, node := range []string{"local_build", "qa_execute"} {
		rec := r.Records[node]
		check := workspace.Check{Run: r.ID, Node: node, Epoch: rec.Epoch, Input: rec.Input, Policy: r.Profile.Policy, Head: c.Head, Source: c.Files["main.go"]}
		argv := []string{"build", "-trimpath", "-buildvcs=false", "-mod=readonly", "-o", "/out/service", "main.go"}
		log, file := []byte{}, "build.log"
		if node == "qa_execute" {
			file = "test.log"
			argv = []string{"test", "-json", "-count=1", "-timeout=20s", "-buildvcs=false", "-mod=readonly", "main.go", "acceptance_test.go"}
			check.Tests = req.TestSource
			for _, q := range req.Criteria {
				log = fmt.Appendf(log, "{\"Action\":\"pass\",\"Test\":%q}\n", q.Check)
			}
			log = append(log, []byte(`{"Action":"pass"}`)...)
		}
		in[node][file] = log
		report := pilot.Receipt{SHA: c.Head, Toolchain: cfg.Checker.Toolchain, LogDigest: domain.Hash(log), CommandHash: domain.Key(cfg.Checker.ImageDigest, argv, check)}
		if node == "qa_execute" {
			report.Passed = 3
			put(node, "qa_results.json", report)
		} else {
			put(node, "build.json", workspace.Evidence{Report: report, Binary: domain.Key("test-only")})
		}
	}
	receipt, e := inspect(t.Context(), records, r, req, in)
	if e != nil || receipt.QA.Passed != 3 || receipt.Tokens != total {
		t.Fatal(e)
	}
	encoded, _ := json.Marshal(receipt)
	if strings.Contains(string(encoded), "private") || strings.Contains(string(encoded), item.Body) {
		t.Fatal("unredacted report")
	}
	for _, file := range []string{"spec/provenance.json", "spec/spec.md", "spec/acceptance.json", "implement/session.json", "implement/main.go", "implement/implementation.json", "local_build/build.json", "local_build/build.log", "qa_plan/acceptance_test.go", "qa_execute/test.log"} {
		node, name, _ := strings.Cut(file, "/")
		prior := in[node][name]
		in[node][name] = []byte("modified")
		if _, e = inspect(t.Context(), records, r, req, in); e == nil {
			t.Fatal("accepted changed", file)
		}
		in[node][name] = prior
	}
	delete(records, "implement")
	if _, e = inspect(t.Context(), records, r, req, in); e == nil {
		t.Fatal("missing checkpoint")
	}
}
