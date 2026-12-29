package console

import (
	"encoding/json"
	"fmt"
	"path/filepath"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/store"
)

func (q *request) profile(p Plan) store.Profile {
	return store.Profile{Project: q.p, Version: "console-v1", Policy: p.Digest, Base: p.Config.Base, Target: "inbox", Build: "disabled", Scenario: "intake"}
}
func (q *request) observe(t Ticket, p Plan) (store.Observation, error) {
	if t.Scope.Project != q.p || t.Scope.Workspace != q.w || t.Scope.Ticket != q.t || !slug.MatchString(q.p) || !private(filepath.Join(q.c.s.root, "runs-"+q.p, "state.sqlite"), false) {
		return store.Observation{}, errMethod
	}
	ctx := q.r.Context()
	db, e := q.c.s.ledger(ctx, q.p)
	if e != nil {
		return store.Observation{}, errMethod
	}
	defer db.Close()
	return db.Observe(ctx, t.Run, t.item(p), q.profile(p), p.Workflow)
}

// Use exact integer micros for accounting. Report an amount only when a
// settlement exists, including when the provider explicitly returned zero.
func usageView(b store.TicketBudget) object {
	out := object{"scope": "ticket_all_revisions", "source": "unknown", "tokens": b.ObservedTokens, "estimated_usd": nil, "settled_usd": nil, "settled_usd_micros": b.SettledCostMicros,
		"recorded_revisions": b.Revisions, "reserved_turns": b.ReservedTurns, "attempts": b.Attempts, "reworks": b.Reworks, "reserved_usd_micros": b.ReservedCostMicros,
		"unsettled_operations": b.UnsettledOperations, "incomplete": b.UnknownUsage, "quota_stopped": b.QuotaStopped}
	if b.ObservedTokens != nil || b.SettledCostMicros != nil {
		out["source"] = "workflow_ledger"
	}
	if v := b.SettledCostMicros; v != nil {
		out["settled_usd"] = json.Number(fmt.Sprintf("%d.%06d", *v/1_000_000, *v%1_000_000))
	}
	return out
}

// Durations describe controller states in whole seconds. They cannot be
// interpreted as model time, cost or an estimate. A skewed clock yields null.
func intervals(events []store.Event, now int64) map[string]int64 {
	if len(events) == 0 || events[0].Time < 1 {
		return nil
	}
	totals := map[string]int64{}
	for i, e := range events {
		end := now
		if i+1 < len(events) {
			end = events[i+1].Time
		}
		if end < e.Time {
			return nil
		}
		switch e.State {
		case "queued", "waiting", "running", "blocked", "reconcile":
			totals[e.State] += end - e.Time
		}
	}
	return totals
}

func attemptView(a store.Attempt, provider string) (object, error) {
	if !slug.MatchString(a.Node) || !slug.MatchString(a.State) || domain.Sensitive([]byte(a.Node+" "+a.State)) {
		return nil, domain.ErrCorrupt
	}
	v := object{"attempt": a.Epoch, "started": a.Started, "node": a.Node, "phase": phaseFor(a.Node), "state": a.State, "input_digest": a.Input, "turn_observed": a.TurnObserved, "usage": nil}
	if a.Manifest != "" {
		v["manifest_digest"] = a.Manifest
	}
	if provider != "" {
		v["provider"] = provider
	}
	if m := a.Metrics; m != nil {
		if m.WallMS < 0 || m.ToolRequests < 0 || m.ToolResults < 0 {
			return nil, domain.ErrCorrupt
		}
		v["tool_requests"], v["tool_results"] = m.ToolRequests, m.ToolResults
		if m.WallMS > 0 {
			v["wall_ms"] = m.WallMS
		}
		if u := m.Cumulative; u != nil {
			for _, n := range []*int64{u.TotalTokens, u.InputTokens, u.OutputTokens, u.CachedInputTokens, u.ReasoningOutputTokens} {
				if n != nil && *n < 0 {
					return nil, domain.ErrCorrupt
				}
			}
			v["usage"] = object{"source": "provider_checkpoint", "scope": "thread_cumulative", "tokens": u.TotalTokens, "input": u.InputTokens, "output": u.OutputTokens,
				"cached_input": u.CachedInputTokens, "reasoning_output": u.ReasoningOutputTokens}
		}
	}
	return v, nil
}

// Return typed, bounded actions and receipts only. Raw thread IDs, prompts,
// tool parameters, provider access state and free-form logs are not exported.
func activity(q *request) (any, error) {
	rev, e := revisionParam(q.r)
	if e != nil {
		return nil, e
	}
	t, p, e := q.current(rev)
	if e != nil {
		return nil, e
	}
	if q.t == portableTicket {
		return q.portableActivity(t)
	}
	if t.Run == "" {
		return nil, domain.ErrWait
	}
	obs, e := q.observe(t, p)
	if e != nil {
		return nil, e
	}
	nodes := map[string]string{}
	for _, n := range obs.Run.Nodes() {
		nodes[n.ID] = n.Provider
	}
	attempts := make([]object, 0, len(obs.Attempts))
	for _, a := range obs.Attempts {
		provider, ok := nodes[a.Node]
		if !ok {
			return nil, domain.ErrCorrupt
		}
		v, e := attemptView(a, provider)
		if e != nil {
			return nil, e
		}
		attempts = append(attempts, v)
	}
	events := make([]object, 0, len(obs.Events))
	for _, event := range obs.Events {
		if !slug.MatchString(event.Event) || !slug.MatchString(event.State) || domain.Sensitive([]byte(event.Event+" "+event.State)) {
			return nil, domain.ErrCorrupt
		}
		v := object{"sequence": event.Seq, "version": event.Version, "epoch": event.Epoch, "action": event.Event, "state": event.State, "occurred": event.Time}
		if _, ok := nodes[event.Node]; ok {
			v["node"] = event.Node
			v["phase"] = phaseFor(event.Node)
		}
		events = append(events, v)
	}
	return object{"scope": t.Scope, "revision_digest": t.Digest, "run_id": t.Run, "version": obs.Run.Version, "state": obs.Run.State,
		"source": "workflow_ledger", "observed_at": q.now, "state_seconds": intervals(obs.Events, q.now), "events": events, "attempts": attempts, "usage": usageView(obs.Budget)}, nil
}
