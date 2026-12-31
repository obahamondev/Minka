//go:build linux

package handoff

import (
	"encoding/json"
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/console"
	"github.com/obahamondev/Minka/internal/design"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/engine"
	"github.com/obahamondev/Minka/internal/guidance"
	"github.com/obahamondev/Minka/internal/phase"
	"github.com/obahamondev/Minka/internal/store"
	"github.com/obahamondev/Minka/internal/worker"
)

const clock int64 = 1800000000
const controller = "bcdefabcdebcdefabcdebcdefabcdebcdefabcde"

// No connector, OS assertion or authority exists in these comparison tests.
func synthetic(t *testing.T) (console.AdmissionReview, worker.Profile) {
	t.Helper()
	s := console.AdmissionScope{Workspace: "workspace", Project: "project", Ticket: "ticket", Creator: "writer", Reviewer: "independent", Revision: 1, RevisionDigest: domain.Key("draft-v1")}
	p := worker.Profile{Project: s.Project, Account: "operator-alias", Model: "synthetic-model", Effort: "low", Toolchain: "go1.26.12",
		WorkerDigest: domain.Key("worker"), CheckerDigest: domain.Key("checker"), WorkDir: "/private/work", CheckerRoot: "/private/checker", Socket: "/private/service.sock"}
	var ticket console.Ticket
	if json.Unmarshal([]byte(`{"import":{"state":"ready"},"issue":{"provider":"github","dependencies_clear":true}}`), &ticket) != nil {
		t.Fatal("ticket")
	}
	ticket.Creator, ticket.Digest, ticket.PolicyVersion, ticket.State, ticket.Run = s.Creator, s.RevisionDigest, 1, "queued", domain.Key("run")
	ticket.Scope = guidance.Scope{Workspace: s.Workspace, Project: s.Project, Ticket: s.Ticket, Revision: 1}
	ticket.Draft = console.Draft{Title: "Local synthetic signal", Context: boundedContext, Requirements: []string{"GET /status returns 200 with a JSON status of online"}, Criteria: []string{"HTTP 200 application/json status=online", "HTTP 405", "HTTP 404"}}
	x := console.AdmissionReview{Scope: s, Ticket: ticket, Members: domain.Key("roles"), Read: domain.Key("probe"), Source: domain.Key("source"), ReadExpires: clock + 500,
		Policy: console.Plan{Version: 1, Digest: domain.Key("policy"), Workflow: domain.Key("graph"), Config: console.Config{
			Tracker: "github", Binding: "ro", Repository: "example/isolated", Branch: "main", Base: engine.Base, Model: p.Model, Target: "local", Build: "go-binary", Approval: "manual", MaxTurns: 2, MaxSeconds: 600, MaxTokens: 8000,
			Files: []string{"main.go"}, Checks: []string{"TestReadiness", "TestMethod", "TestUnknown"}}},
		Ledger: store.ClosedAdmission{Delivery: domain.Key("admission.v1", ticket.Digest), Run: ticket.Run, Pin: domain.Key("origin"), Evidence: domain.Key("ledger"), Created: clock - 20, Deadline: clock + 580}}
	return x, p
}

func testReview(t *testing.T) review {
	t.Helper()
	x, p := synthetic(t)
	r, e := compile(x, p, domain.Key("operator"), controller)
	if e != nil {
		t.Fatal(e)
	}
	return r
}

func TestDisabledReviewPinsAndRejectsDrift(t *testing.T) {
	a := testReview(t).receipt
	if a != testReview(t).receipt || a.Status != "disabled" || a.ExecutionAuthorized || a.LiveVerified ||
		a.From != "console-v1" || a.To != "codex-pilot-v1" || a.Digest != a.digest() || a.Workflow == a.Graph || a.ValidUntil != clock+500 {
		t.Fatal("invalid receipt")
	}
	b, err := json.Marshal(a)
	if err != nil || domain.Sensitive(b) {
		t.Fatal("unsafe receipt")
	}
	for _, secret := range []string{"operator-alias", "/private", "Local synthetic signal", "writer", "example/isolated", "synthetic-model", "GET /status", "online"} {
		if strings.Contains(string(b), secret) {
			t.Fatal("private input in receipt")
		}
	}
	type edit func(*console.AdmissionReview, *worker.Profile)
	for name, alter := range map[string]edit{
		"role":    func(s *console.AdmissionReview, _ *worker.Profile) { s.Scope.Reviewer = s.Scope.Creator },
		"project": func(_ *console.AdmissionReview, p *worker.Profile) { p.Project = "other" },
		"model":   func(_ *console.AdmissionReview, p *worker.Profile) { p.Model = "different" },
		"base":    func(s *console.AdmissionReview, _ *worker.Profile) { s.Policy.Config.Base = controller },
		"files": func(s *console.AdmissionReview, _ *worker.Profile) {
			s.Policy.Config.Files = append(s.Policy.Config.Files, "go.mod")
		},
		"checks": func(s *console.AdmissionReview, _ *worker.Profile) {
			s.Policy.Config.Checks = s.Policy.Config.Checks[:2]
		},
		"revision": func(s *console.AdmissionReview, _ *worker.Profile) { s.Ticket.Scope.Revision++ },
		"policy":   func(s *console.AdmissionReview, _ *worker.Profile) { s.Policy.Version++ },
		"scope":    func(s *console.AdmissionReview, _ *worker.Profile) { s.Ticket.Draft.Context += " Publish a build." },
		"criteria": func(s *console.AdmissionReview, _ *worker.Profile) { s.Ticket.Draft.Criteria[1] = "HTTP 200" },
		"additional requirement": func(s *console.AdmissionReview, _ *worker.Profile) {
			s.Ticket.Draft.Requirements = append(s.Ticket.Draft.Requirements, "additional work")
		},
		"unknown requirement": func(s *console.AdmissionReview, _ *worker.Profile) {
			s.Ticket.Draft.Requirements[0] = "replace all files"
		},
		"unbound":       func(s *console.AdmissionReview, _ *worker.Profile) { s.Read = "" },
		"spent":         func(s *console.AdmissionReview, _ *worker.Profile) { s.Policy.Config.MaxCloudUSD = 1 },
		"extra turns":   func(s *console.AdmissionReview, _ *worker.Profile) { s.Policy.Config.MaxTurns = 3 },
		"no separation": func(_ *console.AdmissionReview, p *worker.Profile) { p.CheckerDigest = p.WorkerDigest },
	} {
		t.Run(name, func(t *testing.T) {
			s, p := synthetic(t)
			alter(&s, &p)
			if r, e := compile(s, p, a.Operator, controller); e == nil || r.receipt != (Receipt{}) {
				t.Fatal("unsafe comparison")
			}
		})
	}
	for name, alter := range map[string]edit{
		"membership": func(s *console.AdmissionReview, _ *worker.Profile) { s.Members = domain.Key("renewed") },
		"reviewer":   func(s *console.AdmissionReview, _ *worker.Profile) { s.Scope.Reviewer = "another" },
		"graph":      func(s *console.AdmissionReview, _ *worker.Profile) { s.Policy.Workflow = domain.Key("replacement") },
		"policy":     func(s *console.AdmissionReview, _ *worker.Profile) { s.Policy.Digest = domain.Key("changed") },
		"budget":     func(s *console.AdmissionReview, _ *worker.Profile) { s.Policy.Config.MaxTokens-- },
		"read":       func(s *console.AdmissionReview, _ *worker.Profile) { s.Read = domain.Key("rescanned") },
		"scope":      func(s *console.AdmissionReview, _ *worker.Profile) { s.Source = domain.Key("other record") },
		"profile":    func(_ *console.AdmissionReview, p *worker.Profile) { p.Socket = "/private/other.sock" },
		"checkout":   func(_ *console.AdmissionReview, p *worker.Profile) { p.WorkDir = "/private/other" },
	} {
		s, p := synthetic(t)
		alter(&s, &p)
		if r, e := compile(s, p, a.Operator, controller); e != nil || r.receipt.Digest == a.Digest || r.receipt.Delivery != a.Delivery {
			t.Fatal("lost original key or reused proof", name, e)
		}
	}
}

func sampleRecords(t *testing.T, r review) (Records, artifacts.Bundle) {
	t.Helper()
	ids := []string{"AC-01", "AC-02", "AC-03"}
	zero := int64(0)
	d := phase.Design{
		Project: r.scope.Project, Revision: r.scope.Revision, Base: r.receipt.Base, Requirement: "GET /status returns 200 with a JSON status of online",
		Outcome: "Signal availability", Risk: "low", Rollout: "Local verification", Rollback: "Discard binary",
		Runtime: "go", Artifact: "binary", Build: "go-binary", Target: "local", Staging: "local", Data: "none", Security: "Loopback", Availability: "Local",
		Decision: "Use an HTTP endpoint", Migration: "none", Alternatives: []string{"Sidecar"}, NonGoals: []string{"Delivery"},
		Interfaces: []string{"routes() http.Handler"}, Criteria: r.contract.Criteria, Budget: r.contract.Limits.Budget, CostMicros: &zero,
		Tasks: []phase.Task{{ID: "implement", Files: []string{"main.go"}, Needs: []string{}, Criteria: ids}},
		Review: design.Model{Schema: design.Schema, Stateless: true, Stores: []design.Store{}, Questions: []design.Question{},
			Architecture: design.Graph{Nodes: []design.Node{{ID: "signal", Kind: "api", Tech: "go", Label: "Status", Purpose: "Describe availability", Boundary: "Loopback", Status: "planned", Requirements: ids, Sources: []string{"requirement"}}}, Edges: []design.Edge{}},
			Overview:     design.Overview{Summary: "Local status check", Actors: []string{"Probe"}, Journeys: []design.Journey{{ID: "check", Actor: "Probe", Capability: "Check service availability", Input: "Request", Output: "Response", Requirements: ids, Nodes: []string{"signal"}}}},
		},
	}
	plan, e := d.Compile(r.contract.Limits)
	if e != nil {
		t.Fatal(e)
	}
	files := artifacts.Bundle{}
	m, e := plan.WriteReview(files, r.scope)
	if e != nil || len(m.Files) != 10 {
		t.Fatal("synthetic package", e)
	}
	v := r.receipt
	a := Records{Review: v.Digest, Run: v.Run, Delivery: v.Delivery, Acknowledgement: "observed",
		Operator: v.Operator, Site: domain.Key("test site"), Cgroup: domain.Key("test delegation"), Launcher: domain.Key("test launcher"),
		Isolation: domain.Key("test isolation"), Agent: r.workerImage, Checker: r.checkerImage, Budget: v.Budget, Checkout: v.Checkout,
		Observed: clock - 10, Expires: clock + 150, Fence: 7}
	a.Decision.ID = domain.Key("synthetic human record")
	a.Decision.Reviewer, a.Decision.Disposition, a.Decision.Review = r.reviewer, "approved", v.Digest
	a.Decision.Manifest, a.Decision.Subject, a.Decision.Revision = m.Digest(), m.Subject(), v.Revision
	a.Decision.Issued, a.Decision.Until = clock-6, clock+300
	a.Lease.Run, a.Lease.Revision, a.Lease.Role, a.Lease.Worker, a.Lease.Input = v.Run, v.RevisionDigest, "implement", a.Agent, m.Subject()
	a.Lease.Epoch, a.Lease.Issued, a.Lease.Until = 7, clock-1, clock+100
	return a, files
}

func TestEvidenceConsistencyNeverGrants(t *testing.T) {
	r := testReview(t)
	a, files := sampleRecords(t, r)
	pin := func(v Records) string { return domain.Key("minka.handoff.records.v1", v) }
	got, e := r.compare(a, pin(a), files, clock)
	if e != nil || got != r.receipt || got.ExecutionAuthorized || got.LiveVerified {
		t.Fatal("expected same disabled receipt", e)
	}
	for name, change := range map[string]func(*Records){
		"unknown ack":             func(v *Records) { v.Acknowledgement = "unknown" },
		"other operator":          func(v *Records) { v.Operator = domain.Key("other") },
		"missing cgroup":          func(v *Records) { v.Cgroup = "" },
		"missing launcher":        func(v *Records) { v.Launcher = "" },
		"isolation absent":        func(v *Records) { v.Isolation = "" },
		"checker alias":           func(v *Records) { v.Checker = v.Agent },
		"expired worker evidence": func(v *Records) { v.Expires = clock },
		"changed profile":         func(v *Records) { v.Agent = domain.Key("substitute") },
		"foreign delivery":        func(v *Records) { v.Delivery = domain.Key("other") },
		"changed budget":          func(v *Records) { v.Budget = domain.Key("extra") },
		"self approval":           func(v *Records) { v.Decision.Reviewer = r.creator },
		"revoked":                 func(v *Records) { v.Decision.Disposition = "revoked" },
		"expired approval":        func(v *Records) { v.Decision.Until = clock },
		"future approval":         func(v *Records) { v.Decision.Issued = clock + 1 },
		"other revision":          func(v *Records) { v.Decision.Revision++ },
		"other review":            func(v *Records) { v.Decision.Review = domain.Key("other") },
		"other manifest":          func(v *Records) { v.Decision.Manifest = domain.Key("other") },
		"other subject":           func(v *Records) { v.Decision.Subject = domain.Key("other") },
		"stale epoch":             func(v *Records) { v.Fence++ },
		"wrong holder":            func(v *Records) { v.Lease.Worker = v.Checker },
		"wrong lease input":       func(v *Records) { v.Lease.Input = domain.Key("other") },
		"expired lease":           func(v *Records) { v.Lease.Until = clock },
		"overlong lease":          func(v *Records) { v.Lease.Until = v.Expires + 1 },
		"lease before review":     func(v *Records) { v.Lease.Issued = v.Decision.Issued - 1 },
	} {
		t.Run(name, func(t *testing.T) {
			v := a
			change(&v)
			// Even an internally rehashed inconsistent input must be rejected.
			if out, e := r.compare(v, pin(v), files, clock); e == nil || out != (Receipt{}) || name == "unknown ack" && !errors.Is(e, domain.ErrUnknown) {
				t.Fatal("unsafe record", e)
			}
		})
	}
	for name := range files {
		corrupted := maps.Clone(files)
		corrupted[name] = []byte("edited")
		if _, err := r.compare(a, pin(a), corrupted, clock); err == nil {
			t.Fatal("tampering", name)
		}
	}
	if _, e = r.compare(a, pin(a), files, r.receipt.ValidUntil); e == nil {
		t.Fatal("expired review")
	}
	if _, e = r.compare(a, domain.Key("unrelated records"), files, clock); e == nil {
		t.Fatal("wrong independent digest")
	}
	files["extra.json"] = []byte("{}")
	if _, e = r.compare(a, pin(a), files, clock); e == nil {
		t.Fatal("additional file")
	}
}
