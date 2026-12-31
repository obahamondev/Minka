//go:build linux

package supervisor

import (
	"context"
	"encoding/json"
	"time"

	"github.com/obahamondev/Minka/internal/agent"
	"github.com/obahamondev/Minka/internal/domain"
)

// The controller cannot supply its own session and token totals at seal
// time. Observe provider events in the opposite direction, before forwarding.
type observation struct {
	ready   chan struct{}
	expires time.Time
	receipt *agent.TurnProof
}

func (s *Server) begin(r Request, deadline time.Time) (*observation, error) {
	key := domain.Key(*r.Scope)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.observations == nil {
		s.observations = map[string]*observation{}
	}
	now := time.Now()
	for k, v := range s.observations {
		if now.After(v.expires) {
			delete(s.observations, k)
		}
	}
	if s.observations[key] != nil || len(s.observations) >= 256 {
		return nil, domain.ErrDenied
	}
	v := &observation{ready: make(chan struct{}), expires: deadline.Add(time.Minute)}
	s.observations[key] = v
	return v, nil
}

func (s *Server) sealed(ctx context.Context, r Request) (*agent.TurnProof, error) {
	s.mu.Lock()
	v := s.observations[domain.Key(*r.Scope)]
	s.mu.Unlock()
	if v == nil || !time.Now().Before(v.expires) {
		return nil, domain.ErrUnknown
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-v.ready:
	}
	if v.receipt == nil {
		return nil, domain.ErrUnknown
	}
	proof := *v.receipt
	return &proof, nil
}

func (g *guard) observe(method string, raw []byte) {
	if g.request.Action != "open" || g.request.Scope == nil || g.invalid || g.complete {
		return
	}
	switch method {
	case "model/rerouted", "account/updated", "error":
		g.invalid = true
		return
	case "thread/tokenUsage/updated", "item/completed", "turn/completed":
	default:
		return
	}
	var message struct {
		Params struct {
			ThreadID, TurnID string
			Turn             struct {
				ID, Status string
				Error      json.RawMessage
			}
			Item       struct{ Type, Phase, Text string }
			TokenUsage struct{ Total struct{ TotalTokens *int64 } }
		}
	}
	if json.Unmarshal(raw, &message) != nil {
		g.invalid = true
		return
	}
	p := message.Params
	if g.stage != 6 || g.thread == "" || g.turn == "" || p.ThreadID != g.thread || method != "turn/completed" && p.TurnID != g.turn {
		g.invalid = true
		return
	}
	switch method {
	case "thread/tokenUsage/updated":
		n := p.TokenUsage.Total.TotalTokens
		if n == nil || *n < g.tokens {
			g.invalid = true
			return
		}
		g.tokens = *n
	case "item/completed":
		if p.Item.Type == "agentMessage" && (p.Item.Phase == "" || p.Item.Phase == "final_answer") {
			if !json.Valid([]byte(p.Item.Text)) || domain.Sensitive([]byte(p.Item.Text)) {
				g.invalid = true
				return
			}
			g.output = agent.AnswerDigest([]byte(p.Item.Text))
		}
	case "turn/completed":
		g.complete = p.Turn.ID == g.turn && p.Turn.Status == "completed" && (len(p.Turn.Error) == 0 || string(p.Turn.Error) == "null")
		if !g.complete {
			g.invalid = true
		}
	}
}

// Called only after both forwarding loops and the process stream have stopped.
func (g *guard) proof() *agent.TurnProof {
	if g.invalid || !g.complete || g.request.Scope == nil || !g.request.Scope.Valid() || g.stage != 6 || !g.account || !g.model || !g.included || !domain.Digest(g.serverID) || !domain.Digest(g.output) || !domain.ID(g.thread) || !domain.ID(g.turn) || g.tokens <= 0 {
		return nil
	}
	return &agent.TurnProof{Scope: domain.Key(*g.request.Scope), Server: g.serverID, Thread: domain.Key("thread", g.thread), Turn: domain.Key("turn", g.turn), Tokens: g.tokens, Output: g.output}
}
