package console

import (
	"slices"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/guidance"
	"github.com/obahamondev/Minka/internal/store"
)

// Limits belong to the policy. Usage is cumulative across revisions. A nil
// balance means there is no measurement from which to derive it.
type reviewBudget struct {
	MaxTokens            int64           `json:"max_tokens"`
	MaxTurns             int             `json:"max_turns"`
	MaxSeconds           int             `json:"max_seconds"`
	MaxCloudUSD          int64           `json:"max_cloud_usd"`
	RemainingTokens      *int64          `json:"remaining_tokens"`
	RemainingTurns       *int            `json:"remaining_turns"`
	RemainingCloudMicros *int64          `json:"remaining_cloud_usd_micros"`
	Usage                *guidance.Usage `json:"usage"`
	ReservedMicros       *int64          `json:"reserved_usd_micros"`
	RunVersion           int64           `json:"run_version,omitempty"`
	Blockers             []string        `json:"blockers"`
}

func budgetForReview(cfg Config, obs *store.Observation) reviewBudget {
	b := reviewBudget{MaxTokens: cfg.MaxTokens, MaxTurns: cfg.MaxTurns, MaxSeconds: cfg.MaxSeconds, MaxCloudUSD: cfg.MaxCloudUSD, Blockers: []string{}}
	if obs == nil {
		b.Blockers = append(b.Blockers, "admission_pending")
		return b
	}
	u := obs.Budget
	b.RunVersion = obs.Run.Version
	if u.ObservedTokens != nil || u.SettledCostMicros != nil {
		b.Usage = &guidance.Usage{Source: "workflow_ledger", Tokens: u.ObservedTokens, SettledMicros: u.SettledCostMicros}
	}
	b.ReservedMicros = &u.ReservedCostMicros
	turns := max(cfg.MaxTurns-u.ReservedTurns, 0)
	b.RemainingTurns = &turns
	if !u.UnknownUsage && u.ObservedTokens != nil {
		tokens := max(cfg.MaxTokens-*u.ObservedTokens, 0)
		b.RemainingTokens = &tokens
	}
	if u.SettledCostMicros != nil {
		amount := max(cfg.MaxCloudUSD*1_000_000-u.ReservedCostMicros, 0)
		amount = max(amount-*u.SettledCostMicros, 0)
		b.RemainingCloudMicros = &amount
	}
	if u.UnknownUsage || u.ReservedTurns > 0 && u.ObservedTokens == nil {
		b.Blockers = append(b.Blockers, "usage_unresolved")
	}
	if u.QuotaStopped || turns == 0 || b.RemainingTokens != nil && *b.RemainingTokens == 0 {
		b.Blockers = append(b.Blockers, "budget_exhausted")
	}
	// Console policy permits no cloud spend. Never move unresolved reservations
	// or paid side effects into a fresh revision.
	if u.UnsettledOperations != 0 || u.ReservedCostMicros != 0 || u.SettledCostMicros != nil && *u.SettledCostMicros > 0 {
		b.Blockers = append(b.Blockers, "review_cloud_spend")
	}
	if obs.Run.State == "running" || obs.Run.State == "reconcile" || obs.Run.Active != "" {
		b.Blockers = append(b.Blockers, "run_in_flight")
	}
	return b
}

type outputRef struct {
	Node   string `json:"node"`
	Digest string `json:"digest"`
}

type reviewContext struct {
	Remaining []string     `json:"remaining_checks"`
	Manifest  string       `json:"manifest_digest,omitempty"`
	Delta     string       `json:"delta_digest,omitempty"`
	Budget    reviewBudget `json:"budget"`
	Warnings  []string     `json:"warnings"`
	Prior     string       `json:"before,omitempty"`
	Outputs   []outputRef  `json:"affected_outputs"`
}

func (q *request) reviewContext(t Ticket, p Plan, affected []string) (reviewContext, error) {
	context := reviewContext{Warnings: []string{"worker_not_authorized", "hard_gates_preserved", "incremental_cost_unknown", "eta_unknown"}, Outputs: []outputRef{}}
	if observedTicket(q.t) {
		archive, e := q.observation()
		if e != nil {
			return context, e
		}
		tokens := int64(archive.Tokens)
		context.Budget = budgetForReview(p.Config, nil)
		context.Budget.Blockers = []string{"portable_read_only"}
		context.Budget.Usage = &guidance.Usage{Source: "portable_journal", Tokens: &tokens}
		context.Warnings = []string{"portable_read_only"}
		return context, nil
	}
	var obs *store.Observation
	if t.Run != "" {
		value, e := q.observe(t, p)
		if e != nil {
			return context, e
		}
		obs = &value
		for _, id := range affected {
			if rec := obs.Run.Records[id]; rec.Output != "" {
				if !domain.Digest(rec.Output) {
					return context, domain.ErrCorrupt
				}
				context.Outputs = append(context.Outputs, outputRef{id, rec.Output})
			}
		}
	}
	// Allowed commands are not proof of completed checks. Include required
	// upstream checks for a late restart whenever their evidence is missing.
	context.Remaining = []string{}
	for _, node := range q.c.graph.Nodes {
		if !node.Active() || node.ID == "promotion_gate" && q.c.graph.Mode != "production" || !slices.Contains([]string{"wait", "check", "release-build"}, node.Kind) {
			continue
		}
		if obs == nil || obs.Run.Records[node.ID].State != "succeeded" || slices.Contains(affected, node.ID) {
			context.Remaining = append(context.Remaining, node.ID)
		}
	}
	context.Budget = budgetForReview(p.Config, obs)
	if p.Config.Tracker != "local" {
		_, _, source, err := q.trackerReview(t, p)
		if err != nil {
			return context, err
		}
		if source == nil {
			context.Budget.Blockers = append(context.Budget.Blockers, "current_tracker_change_required")
		} else {
			context.Warnings = append(context.Warnings, "external_change", "local_revision_only")
		}
	}
	prior, e := q.priorDesign(t)
	if e != nil {
		return context, e
	}
	context.Prior = prior
	if prior != "" {
		context.Warnings = append(context.Warnings, "design_review_required")
	}
	return context, nil
}

// An Inbox action is a capability hint for this read only. decide checks the
// live role and subject again, inside the transaction that records the answer.
type reviewView struct {
	ReviewRequest
	Allowed []string `json:"allowed_decisions"`
}

func (q *request) projectReview(t Ticket, p Plan, x ReviewRequest, active bool, budget reviewBudget) (reviewView, error) {
	if x.Subject != x.subject(t, p) || x.Author != t.Creator {
		return reviewView{}, domain.ErrCorrupt
	}
	if x.Status == "pending" && x.Expires <= q.now {
		x.Status = "expired"
	}
	allowed := []string{}
	if active && x.Status == "pending" {
		switch {
		case x.Kind == guidance.NeedsInput && x.Author == q.who.User.ID && ranks[q.role] >= ranks["editor"]:
			allowed = append(allowed, "answer")
		case slices.Contains([]string{"design", guidance.Change}, x.Kind) && x.Author != q.who.User.ID && ranks[q.role] >= ranks["admin"]:
			allowed = append(allowed, "reject")
			if x.Kind == "design" || len(budget.Blockers) == 0 {
				allowed = append(allowed, "approve")
			}
		}
	}

	return reviewView{x, allowed}, nil
}

func (q *request) reviewCurrent(t Ticket, p Plan) (bool, error) {
	var current int
	e := q.tx.QueryRow(`SELECT t.revision=? AND p.version=? FROM tickets t JOIN projects p ON p.workspace=t.workspace AND p.id=t.project
        WHERE t.workspace=? AND t.project=? AND t.id=?`, t.Scope.Revision, p.Version, q.w, q.p, q.t).Scan(&current)

	return current == 1, e
}

func (q *request) ticketReviews(t Ticket, p Plan, active bool, budget reviewBudget) ([]reviewView, error) {
	rows, e := q.tx.Query("SELECT "+inboxFields+` FROM inbox WHERE workspace=? AND project=? AND ticket=? AND revision=?
      ORDER BY CASE WHEN status='pending' AND expires>? THEN 0 ELSE 1 END,rowid DESC LIMIT 100`, q.w, q.p, q.t, t.Scope.Revision, q.now)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []reviewView{}
	for rows.Next() {
		x, e := readRequest(rows)
		if e != nil {
			return nil, e
		}
		v, e := q.projectReview(t, p, x, active, budget)
		if e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func governance(q *request) (any, error) {
	rev, e := revisionParam(q.r)
	if e != nil {
		return nil, e
	}
	t, p, e := q.current(rev)
	if e != nil {
		return nil, e
	}
	current, e := q.reviewCurrent(t, p)
	if e != nil {
		return nil, e
	}
	ctx, e := q.reviewContext(t, p, nil)
	if e != nil {
		return nil, e
	}
	if !current {
		ctx.Warnings = append(ctx.Warnings, "stale_revision_or_policy")
	}
	summary, e := q.summary(t)
	if e != nil {
		return nil, e
	}
	requests, e := q.ticketReviews(t, p, current && !observedTicket(q.t), ctx.Budget)
	if e != nil {
		return nil, e
	}
	return object{"scope": t.Scope, "revision_digest": t.Digest, "policy_digest": p.Digest, "timeline": summary,
		"budget": ctx.Budget, "warnings": ctx.Warnings, "requests": requests, "remaining_checks": ctx.Remaining, "execution_authorized": false,
		"can_request_change": current && ranks[q.role] >= ranks["editor"] && q.who.User.ID == t.Creator && len(ctx.Budget.Blockers) == 0}, nil
}

func previewGuidance(q *request) (any, error) {
	return processGuidance(q, true)
}
