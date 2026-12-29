//go:build linux

package supervisor

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/agent"
	"github.com/obahamondev/Minka/internal/domain"
)

func TestSealedObservation(t *testing.T) {
	p := example()
	r := sample(p)
	r.Action = "open"
	r.Policy = domain.Key("policy")
	scope := Scope{Run: domain.Key("run"), Input: domain.Key("in"), Role: "spec", Model: p.Model, Effort: p.Effort, Epoch: 3, Account: p.Account, Policy: r.Policy}
	scope.Workspace = domain.Key(scope.Run, scope.Role, scope.Epoch)
	r.Scope = &scope
	const thread = "private-thread"
	const turn = "private-turn"
	const output = `{"summary":"private result"}`
	tokens := int64(11)
	metrics := &agent.Metrics{Access: agent.Preflight{Initialized: true, ChatGPT: true, ModelAndEffort: true, IncludedUsage: true}, Cumulative: &agent.UsageSnapshot{TotalTokens: &tokens}, Server: domain.Key("example"), Output: agent.AnswerDigest([]byte(output))}
	session := agent.Session{Thread: thread, Turn: turn, Provider: "codex", Scope: scope, Total: &tokens, Metrics: metrics}
	for _, scenario := range []string{"ok", "no-usage", "wrong-turn", "no-output", "incomplete", "rerouted", "decreasing", "failed"} {
		t.Run(scenario, func(t *testing.T) {
			g := guard{stage: 6, request: r, thread: thread, turn: turn, account: true, model: true, included: true, serverID: metrics.Server}
			event := func(name string, params object) {
				params["threadId"] = thread
				if name != "turn/completed" {
					params["turnId"] = turn
				}
				raw, _ := json.Marshal(object{"method": name, "params": params})
				if _, e := g.server(raw); e != nil {
					t.Fatal(e)
				}
			}
			usage := func(n int64) {
				event("thread/tokenUsage/updated", object{"tokenUsage": object{"total": object{"totalTokens": n}}})
			}
			if scenario != "no-usage" {
				usage(tokens)
			}
			if scenario == "decreasing" {
				usage(tokens - 1)
			}
			if scenario != "no-output" {
				event("item/completed", object{"item": object{"type": "agentMessage", "phase": "final_answer", "text": output}})
			}
			if scenario == "rerouted" {
				event("model/rerouted", object{})
			}
			id, status := turn, "completed"
			if scenario == "wrong-turn" {
				id = "other"
			}
			if scenario == "failed" {
				status = "failed"
			}
			if scenario != "incomplete" {
				event("turn/completed", object{"turn": object{"id": id, "status": status}})
			}
			proof := g.proof()
			if scenario != "ok" {
				if proof != nil {
					t.Fatal("unproven answer")
				}
				return
			}
			if proof == nil || !proof.Matches(session) {
				t.Fatal("inconsistent observation")
			}
			data, _ := json.Marshal(proof)
			if strings.Contains(string(data), "private") || strings.Contains(string(data), p.Account) {
				t.Fatal("raw identity or answer in proof")
			}
			forged := session
			forged.Scope.Epoch++
			if proof.Matches(forged) {
				t.Fatal("stale lease")
			}
			forged = session
			forged.Turn = "other"
			if proof.Matches(forged) {
				t.Fatal("wrong turn")
			}
			s := Server{}
			pending, e := s.begin(r, time.Now().Add(time.Minute))
			if e != nil {
				t.Fatal(e)
			}
			if _, e = s.begin(r, time.Now().Add(time.Minute)); e == nil {
				t.Fatal("duplicate launch")
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if _, e = s.sealed(ctx, r); e == nil {
				t.Fatal("active process")
			}
			pending.receipt = proof
			close(pending.ready)
			sealed, e := s.sealed(t.Context(), r)
			if e != nil || *sealed != *proof {
				t.Fatal("missing receipt", e)
			}
			other := scope
			other.Epoch++
			wrong := r
			wrong.Scope = &other
			if _, e = s.sealed(t.Context(), wrong); e == nil {
				t.Fatal("crossed scopes")
			}
		})
	}
}
