package engine

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/obahamondev/Minka/internal/agent"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/phase"
	"github.com/obahamondev/Minka/internal/store"
	"strings"
	"testing"
	"time"
)

type scriptedRuntime struct{}

func (scriptedRuntime) Name() string { return "codex" }
func (scriptedRuntime) Run(ctx context.Context, r agent.Request) (agent.Result, error) {
	if r.Resume != nil || r.Scope.Role != "triage" || !strings.Contains(r.Prompt, "work-item.json") {
		return agent.Result{}, domain.ErrInvalid
	}
	session := agent.Session{Scope: r.Scope, Provider: "codex", Thread: "isolated-role"}
	if e := r.Checkpoint(session); e != nil {
		return agent.Result{}, e
	}
	session.Turn = "call"
	if e := r.Checkpoint(session); e != nil {
		return agent.Result{}, e
	}
	output, _ := json.Marshal(phase.Triage{Route: "implement", Scope: []string{"HTTP"}, Evidence: []string{"ticket"}, Type: "feature", Priority: "P1", Risk: "low", Estimate: "small"})
	used := int64(7)
	return agent.Result{Session: session, Output: output, Tokens: &used}, r.Validate(output)
}

type stepFunc func(context.Context, *Step) error

func (f stepFunc) Execute(ctx context.Context, s *Step) error { return f(ctx, s) }
func TestRoleBridge(t *testing.T) {
	c, id := setup(t, "green")
	ctx := t.Context()
	r, e := c.State.Load(ctx, id)
	if e != nil {
		t.Fatal(e)
	}
	r.Item.Native = "18"
	r.Workflow.Mode = "preview"
	policy := AgentPolicy{Model: "stub", Effort: "medium", Account: "test", Roles: map[string]Role{"triage": {Instruction: "Classify", Schema: json.RawMessage(`{"type":"object"}`)}}, Project: phase.Policy{Project: r.Item.Project, Base: r.Profile.Base}}
	r.Profile.Policy = domain.Key(policy)
	a, e := c.State.Admit(ctx, r.Item, "bridge", r.Workflow, r.Profile)
	if e != nil {
		t.Fatal(e)
	}
	c.Worker = &AgentExecutor{DB: c.State, Runtime: scriptedRuntime{}, Policy: policy, Deterministic: stepFunc(func(_ context.Context, s *Step) error { return s.Output.JSON("work-item.json", s.Run.Item) })}
	c.Refresh = func(context.Context, *store.Run) error { return nil }
	after, e := c.Advance(ctx, a.ID, false, "triage")
	if e != nil {
		t.Fatal(e)
	}
	rec := after.Records["triage"]
	l := store.Lease{Run: after, Node: after.Workflow.Nodes[1], Epoch: rec.Epoch, Input: rec.Input}
	saved, e := c.State.Session(ctx, l)
	if e != nil || saved == nil || saved.Turn != "call" || after.Usage.Tokens == nil || *after.Usage.Tokens != 7 {
		t.Fatal(e)
	}
	saved.Turn = "stale"
	if e = c.State.SaveSession(ctx, l, *saved); !errors.Is(e, domain.ErrStale) {
		t.Fatal(e)
	}
}
func TestCancellationFencesWorker(t *testing.T) {
	c, id := setup(t, "green")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	c.Worker = stepFunc(func(work context.Context, s *Step) error {
		if e := c.State.Cancel(ctx, id); e != nil {
			return e
		}
		select {
		case <-work.Done():
			return work.Err()
		case <-time.After(3 * time.Second):
			t.Error("worker never interrupted")
			return nil
		}
	})
	_, e := c.Advance(ctx, id, false, "")
	if !errors.Is(e, domain.ErrStale) {
		t.Fatal(e)
	}
	r, e := c.State.Load(ctx, id)
	if e != nil || r.State != "canceled" {
		t.Fatal(e)
	}
}
