//go:build linux

package codexpilot

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/agent"
	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/design"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/engine"
	"github.com/obahamondev/Minka/internal/phase"
	"github.com/obahamondev/Minka/internal/pilot"
	"github.com/obahamondev/Minka/internal/store"
	"github.com/obahamondev/Minka/internal/workflow"
	"github.com/obahamondev/Minka/internal/workspace"
)

// The scripted peer exists only in tests. It never has access to a worker,
// account, host application or executable. Its source is deliberately inert.
type testAuthority struct{}

func (testAuthority) Check(context.Context, store.Profile, domain.Item, string) error { return nil }
func (testAuthority) Confirm(_ context.Context, d store.Decision, _ store.Profile) error {
	if d.Actor != "test-reviewer" {
		return domain.ErrDenied
	}
	return nil
}
func (testAuthority) Seal(context.Context, agent.Scope) (agent.TurnProof, error) {
	return agent.TurnProof{}, domain.ErrDenied
}
func (testAuthority) Open(context.Context, agent.Scope, *workspace.Checkout) (io.ReadWriteCloser, error) {
	return nil, domain.ErrDenied
}

type protocolFixture struct {
	p      *Pilot
	calls  []agent.Scope
	design phase.Design
}

func (f *protocolFixture) Execute(ctx context.Context, s *engine.Step) error {
	if s.Node.Kind != "agent" {
		return f.p.Execute(ctx, s)
	}
	return f.p.executeRole(ctx, s, &testLink{f: f})
}

type testLink struct {
	f      *protocolFixture
	author bool
}

const inert = "package main\n// Protocol fixture only. Never executed.\nfunc main(){}\n"

func (s *testLink) changes(context.Context) (map[string][]byte, error) {
	if !s.author {
		return nil, nil
	}
	return map[string][]byte{"main.go": []byte(inert)}, nil
}
func (s *testLink) Open(_ context.Context, scope agent.Scope) (io.ReadWriteCloser, error) {
	s.author = scope.Role == "implement"
	s.f.calls = append(s.f.calls, scope)
	client, peer := net.Pipe()
	peer.SetDeadline(time.Now().Add(4 * time.Second))
	go func() {
		defer peer.Close()
		in, out := json.NewDecoder(peer), json.NewEncoder(peer)
		thread, turn := "scripted-"+scope.Role, "turn-"+scope.Role
		sandbox, kind, expect := "read-only", "readOnly", "GET /healthz"
		var result any = s.f.design
		if s.author {
			sandbox, kind, expect = "workspace-write", "workspaceWrite", "Decision from approved spec"
			result = engine.Fact{Summary: "Wrote one file", Evidence: []string{"main.go"}}
		}
		for _, method := range []string{"initialize", "initialized", "account/read", "model/list", "account/rateLimits/read", "thread/start", "turn/start"} {
			var msg struct {
				ID     int
				Method string
				Params struct {
					Cwd, Sandbox, Model, ThreadID, ApprovalPolicy string
					Input                                         []struct{ Text string }
					OutputSchema                                  struct {
						AdditionalProperties *bool
						Required             []string
					}
					SandboxPolicy struct {
						Type          string
						NetworkAccess *bool
						WritableRoots []string
					}
				}
			}
			if in.Decode(&msg) != nil || msg.Method != method {
				return
			}
			p := msg.Params
			var response object
			switch method {
			case "initialize":
				response = object{"userAgent": "in-memory"}
			case "initialized":
				continue
			case "account/read":
				response = object{"account": object{"type": "chatgpt"}, "requiresOpenaiAuth": true}
			case "model/list":
				response = object{"data": []object{{"model": scope.Model, "supportedReasoningEfforts": []object{{"reasoningEffort": scope.Effort}}}}}
			case "account/rateLimits/read":
				response = object{"ordinaryUsageAllowed": true, "rateLimits": object{}}
			case "thread/start":
				if p.Cwd != "/work" || p.Sandbox != sandbox || p.Model != scope.Model || p.ApprovalPolicy != "on-request" {
					return
				}
				response = object{"thread": object{"id": thread}, "model": scope.Model, "modelProvider": "openai", "cwd": "/work", "approvalPolicy": "on-request", "sandbox": object{"type": kind, "networkAccess": false}}
			case "turn/start":
				policy := p.SandboxPolicy
				if p.ThreadID != thread || p.ApprovalPolicy != "on-request" || policy.Type != kind || policy.NetworkAccess == nil || *policy.NetworkAccess || p.OutputSchema.AdditionalProperties == nil || *p.OutputSchema.AdditionalProperties || len(p.OutputSchema.Required) == 0 || len(p.Input) != 1 || !strings.Contains(p.Input[0].Text, expect) {
					return
				}
				if s.author && (len(policy.WritableRoots) != 1 || policy.WritableRoots[0] != "/work" || strings.Contains(p.Input[0].Text, "triage.json") || strings.Contains(p.Input[0].Text, "scripted-spec")) {
					return
				}
				response = object{"turn": object{"id": turn, "status": "inProgress"}}
			}
			if out.Encode(object{"id": msg.ID, "result": response}) != nil {
				return
			}
		}
		final, _ := json.Marshal(result)
		out.Encode(object{"method": "thread/tokenUsage/updated", "params": object{"threadId": thread, "turnId": turn, "tokenUsage": object{"total": object{"totalTokens": 11}}}})
		out.Encode(object{"method": "item/completed", "params": object{"threadId": thread, "turnId": turn, "item": object{"type": "agentMessage", "phase": "final_answer", "text": string(final)}}})
		out.Encode(object{"method": "turn/completed", "params": object{"threadId": thread, "turn": object{"id": turn, "status": "completed"}}})
	}()
	return client, nil
}
func setup(t *testing.T) (*protocolFixture, *domain.Item) {
	t.Helper()
	ctx := t.Context()
	home := t.TempDir()
	db, e := store.SQLite(ctx, filepath.Join(home, "state"))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { db.Close() })
	objects, e := artifacts.Open(filepath.Join(home, "cas"))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { objects.Close() })
	raw, e := os.ReadFile("../../workflows/codex-pilot.yaml")
	if e != nil {
		t.Fatal(e)
	}
	w, e := workflow.Parse(raw)
	if e != nil {
		t.Fatal(e)
	}
	var item domain.Item
	raw, e = os.ReadFile("../../testdata/health.json")
	if e != nil || domain.Strict(raw, &item) != nil {
		t.Fatal(e)
	}
	c := Config{WorkDir: home, Account: "fixture", Model: "fixture", Effort: "medium", WorkerDigest: domain.Key("scripted"), Authority: testAuthority{}, Current: func(context.Context) (domain.Item, error) { return item, nil }}
	p, e := assemble(db, objects, w, c, item)
	if e != nil {
		t.Fatal(e)
	}
	zero := int64(0)
	checks, _ := pilot.Contract(item)
	f := &protocolFixture{p: p, design: phase.Design{
		Project: item.Project, Revision: item.Revision, Base: engine.Base, Requirement: item.Body, Outcome: "Signal readiness", Risk: "low", Rollout: "Run checks", Rollback: "Discard binary", Runtime: "go", Artifact: "binary", Build: "go-binary", Target: "local", Staging: "local", Data: "none", Security: "Loopback", Availability: "Local", Decision: "Decision from approved spec", Migration: "none",
		Alternatives: []string{"proxy"}, NonGoals: []string{"Remote delivery"}, Interfaces: []string{"routes() http.Handler"}, Criteria: criteria(checks), Tasks: []phase.Task{{ID: "implement", Files: []string{"main.go"}, Needs: []string{}, Criteria: []string{"AC-01", "AC-02", "AC-03"}}}, Budget: w.Defaults.Budget, CostMicros: &zero}}
	ids := []string{"AC-01", "AC-02", "AC-03"}
	f.design.Review =
		design.Model{
			Schema: design.Schema, Stateless: true, Stores: []design.Store{}, Questions: []design.Question{},
			Architecture: design.Graph{Nodes: []design.Node{{ID: "readiness", Kind: "api", Tech: "go", Label: "Readiness", Purpose: "Return the local readiness result", Boundary: "Loopback", Status: "planned", Requirements: ids, Sources: []string{"requirement"}}}, Edges: []design.Edge{}},
			Overview:     design.Overview{Summary: "A probe can check the local process.", Actors: []string{"Probe"}, Journeys: []design.Journey{{ID: "check", Actor: "Probe", Capability: "Check readiness", Input: "HTTP request", Output: "HTTP response", Requirements: ids, Nodes: []string{"readiness"}}}},
		}
	p.control.Worker = f
	return f, &item
}
func TestTwoRoleProtocol(t *testing.T) {
	f, current := setup(t)
	p := f.p
	ctx := t.Context()
	r, e := p.Advance(ctx)
	if e != nil {
		t.Fatal(e)
	}
	if r.Wait == nil || r.Wait.Node != "spec_gate" || r.Active != "" || r.Usage.Turns != 1 || len(f.calls) != 1 {
		t.Fatal(r.State, r.Reason, r.Usage)
	}
	d := store.Decision{Run: r.ID, Subject: domain.Key("old"), Actor: "test-reviewer", Delivery: "grant", Allow: true}
	if e = p.Decide(ctx, d); !errors.Is(e, domain.ErrStale) {
		t.Fatal(e)
	}
	d.Subject = r.Wait.Subject
	d.Actor = "unauthorized"
	if e = p.Decide(ctx, d); !errors.Is(e, domain.ErrDenied) {
		t.Fatal(e)
	}
	d.Actor = "test-reviewer"
	original := *current
	current.Revision = "changed"
	if e = p.Decide(ctx, d); !errors.Is(e, domain.ErrStale) {
		t.Fatal(e)
	}
	*current = original
	if r2, e := p.Advance(ctx); e != nil || r2.Version != r.Version || len(f.calls) != 1 {
		t.Fatal("repeated parked work", e)
	}
	if e = p.Decide(ctx, d); e != nil {
		t.Fatal(e)
	}
	after, e := p.control.Advance(ctx, r.ID, false, "implement")
	if e != nil {
		t.Fatal(e)
	}
	if len(f.calls) != 2 || f.calls[0].Role != "spec" || f.calls[1].Role != "implement" || f.calls[0].Workspace == f.calls[1].Workspace || after.Usage.Turns != 2 || after.Usage.Tokens == nil || *after.Usage.Tokens != 22 {
		t.Fatal(after.Usage)
	}
	outputs, e := p.control.Read(ctx, after)
	if e != nil {
		t.Fatal(e)
	}
	var candidate pilot.Candidate
	dev := outputs["implement"]
	if dev.Decode("candidate.json", &candidate) != nil || !domain.SHA(candidate.Head) || candidate.Base != engine.Base || domain.Hash(dev["candidate.patch"]) != candidate.Diff || candidate.Files["main.go"] != domain.Hash([]byte(inert)) {
		t.Fatal(candidate)
	}
	for _, n := range after.Nodes() {
		if n.Kind != "agent" {
			continue
		}
		rec := after.Records[n.ID]
		stored, e := p.control.State.Session(ctx, store.Lease{Run: after, Node: n, Epoch: rec.Epoch, Input: rec.Input})
		if e != nil || stored == nil || stored.Thread != "scripted-"+n.ID || stored.Turn != "turn-"+n.ID || stored.Total == nil || *stored.Total != 11 {
			t.Fatal(n.ID, stored, e)
		}
	}
	// No toolchain image or authorization was installed. Never execute the
	// fixture code on the host, and never turn a model assertion into a pass.
	if _, e = p.Advance(ctx); !errors.Is(e, domain.ErrDenied) {
		t.Fatal(e)
	}
	final, e := p.control.State.Load(ctx, r.ID)
	if e != nil || final.State != "blocked" || final.Records["qa_execute"].Epoch != 0 || len(f.calls) != 2 {
		t.Fatal("missing independent worker", e)
	}
}
func TestSpecCannotWeakenChecks(t *testing.T) {
	f, _ := setup(t)
	f.design.Criteria[0].Expected = "HTTP 500"
	if _, e := f.p.Advance(t.Context()); !errors.Is(e, domain.ErrDenied) || len(f.calls) != 1 {
		t.Fatal(e)
	}
	r, e := f.p.Advance(t.Context())
	if e != nil || r.State != "blocked" || r.Wait != nil || r.Records["implement"].Epoch != 0 || len(f.calls) != 1 {
		t.Fatal(e)
	}
}
