package store

import (
	"context"
	"database/sql"
	"errors"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/workflow"
	"slices"
	"time"
)

type Lease struct {
	RemainingTokens *int64
	Run             *Run
	Node            workflow.Node
	Epoch           int64
	Input           string
}

func (l Lease) Key() string { return domain.Key(l.Run.ID, l.Node.ID, l.Input) }
func (t *transaction) check(id, node string, epoch int64) (*Run, error) {
	r, e := t.load(id)
	if e != nil {
		return nil, e
	}
	if !r.Held(node, epoch, t.now) {
		return nil, domain.ErrStale
	}
	return r, nil
}
func (t *transaction) wait(r *Run, n workflow.Node, kind string, watch *Watch) error {
	subject := domain.Key(r.ID, n.ID, kind, r.Input(n), r.Version, r.Profile.Policy, r.Deadline)
	if watch != nil {
		if kind != "source_signal" || !watch.valid(n.ID) || r.Workflow.Mode == "fixture" || r.Workflow.Mode == "pilot" || n.Kind != "check" && n.ID != "merge" && n.ID != "build" {
			return domain.ErrDenied
		}
		subject = domain.Key(subject, *watch)
	} else if kind == "source_signal" {
		return domain.ErrInvalid
	}
	r.Wait = &Wait{Watch: watch, Node: n.ID, Kind: kind, Subject: subject, Cursor: r.Version, Expires: min(t.now+900, r.Deadline)}
	if n.Kind == "wait" && n.ID != "children" {
		r.Wait.Evidence = r.gateEvidence(n)
		r.Wait.Subject = r.gateSubject(n, r.Wait)
		if !domain.Digest(r.Wait.Evidence) || !r.validGate(n, r.Wait) {
			return domain.ErrInvalid
		}
	}
	if watch != nil {
		if n.ID == "merge" {
			gate := r.Records["ci_merge_gate"].Approval
			if gate == nil {
				return domain.ErrDenied
			}
			r.Wait.Expires = min(r.Wait.Expires, gate.Expires)
		}
		r.Wait.InspectAt = t.now + 60
	}
	r.State = "waiting"
	r.Reason = kind
	return t.save(r, n.ID, "waiting")
}
func (t *transaction) allocate(r *Run, n workflow.Node, seconds int64) (*Lease, error) {
	budget := r.Workflow.Defaults.Budget
	rec := r.Records[n.ID]
	var remaining *int64
	if n.Kind == "agent" {
		usage, e := t.budget(t.ctx, t.tx, r.Item.Ref)
		if e != nil {
			return nil, e
		}
		meter := usage.meter()
		if rec.Tries >= budget.Attempts || meter.Admit(budget) != nil || usage.available(budget.Spend*1_000_000) < 0 {
			return nil, t.stop(r, "blocked", "budget")
		}
		if budget.Tokens != nil {
			left := *budget.Tokens
			if usage.ObservedTokens != nil {
				left -= *usage.ObservedTokens
			}
			remaining = &left
		}
		r.Usage.Turns++
		r.Usage.Attempts++
	} else if rec.Tries >= 3 {
		return nil, t.stop(r, "blocked", "retry_limit")
	}
	r.Epoch++
	r.Active = n.ID
	r.LeaseUntil = min(t.now+seconds, r.Deadline)
	r.State = "running"
	r.Reason = ""
	r.RetryAt = 0
	rec.Epoch = r.Epoch
	rec.Input = r.Input(n)
	rec.State = "running"
	rec.Tries++
	r.Records[n.ID] = rec
	if e := t.exec("INSERT INTO slots VALUES('controller',?,?,?)", r.ID, r.Epoch, r.LeaseUntil); e != nil {
		return nil, e
	}
	if e := t.exec("INSERT INTO attempts(run_id,epoch,node,input_hash,started,state) VALUES(?,?,?,?,?,'running')", r.ID, r.Epoch, n.ID, rec.Input, t.now); e != nil {
		return nil, e
	}
	if e := t.save(r, n.ID, "claimed"); e != nil {
		return nil, e
	}
	return &Lease{Run: r, Node: n, Epoch: r.Epoch, Input: rec.Input, RemainingTokens: remaining}, nil
}

// Claim reserves capacity and turn budget in the same transaction. Nil with
// no error means the run is parked or terminal. No polling goroutine is kept.
func (s *DB) Claim(ctx context.Context, id string, duration time.Duration) (*Lease, error) {
	seconds := int64(duration / time.Second)
	if seconds < 1 || seconds > 3600 {
		return nil, domain.ErrInvalid
	}
	var l *Lease
	e := s.write(ctx, func(t *transaction) error {
		r, e := t.load(id)
		if e != nil {
			return e
		}
		if r.Profile.Target == "inbox" {
			return domain.ErrDenied
		}
		if r.Terminal() || r.State == "blocked" || r.State == "reconcile" {
			return nil
		}
		if r.State == "running" {
			if r.LeaseUntil > t.now {
				return domain.ErrBusy
			}
			if e = t.expire(r); e != nil {
				return e
			}
			if r.State != "queued" {
				return nil
			}
		}
		var revoked int
		if e = t.row("SELECT COUNT(*) FROM revocations WHERE policy_hash=?", r.Profile.Policy).Scan(&revoked); e != nil {
			return e
		}
		if revoked > 0 {
			return t.stop(r, "revoked", "policy_revoked")
		}
		if r.Route == "rollback" && (t.now >= r.Deadline || r.Wait != nil && r.Wait.Expires <= t.now) {
			return t.stop(r, "incident", "recovery_timeout")
		}
		if t.now >= r.Deadline {
			return t.stop(r, "blocked", "deadline")
		}
		if r.Wait != nil {
			if r.Wait.Expires <= t.now {
				return t.stop(r, "blocked", "wait_expired")
			}
			return nil
		}
		if r.RetryAt > t.now {
			return nil
		}
		ok, e := t.dependencies(r)
		if e != nil {
			return e
		}
		if !ok {
			if r.Reason == "dependencies" {
				return nil
			}
			return t.stop(r, "waiting", "dependencies")
		}
		n, e := r.Next()
		if e != nil {
			return e
		}
		if valid, err := t.granted(r, n.ID); err != nil {
			return err
		} else if !valid {
			return t.stop(r, "blocked", "grant_expired")
		}
		if n.Kind == "wait" {
			return t.wait(r, n, n.ID, nil)
		}
		var owner string
		var expires int64
		e = t.row("SELECT run_id,expires FROM slots WHERE resource='controller'").Scan(&owner, &expires)
		if e != nil && !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		if owner != "" {
			if expires > t.now {
				return domain.ErrBusy
			}
			expired, err := t.load(owner)
			if err != nil {
				return err
			}
			if e = t.expire(expired); e != nil {
				return e
			}
		}
		l, e = t.allocate(r, n, seconds)
		return e
	})
	if e != nil {
		return nil, e
	}
	return l, nil
}

// ValidateLease rechecks the exact reservation after a potentially slow
// authorization or handshake. It neither extends the lease nor emits an event.
func (s *DB) ValidateLease(ctx context.Context, l Lease) error {
	return s.write(ctx, func(t *transaction) error { return t.validateLease(l) })
}

func (t *transaction) validateLease(l Lease) error {
	if l.Run == nil || l.Epoch < 1 || !domain.Digest(l.Input) {
		return domain.ErrInvalid
	}
	r, e := t.check(l.Run.ID, l.Node.ID, l.Epoch)
	if e != nil {
		return e
	}
	n, e := r.Next()
	if e != nil || domain.Key(n) != domain.Key(l.Node) || r.Input(n) != l.Input || r.Pin != l.Run.Pin || r.Profile != l.Run.Profile {
		return domain.ErrStale
	}
	var valid int
	e = t.row(`SELECT COUNT(*) FROM slots s JOIN work_items w ON w.current_run=s.run_id
 WHERE s.resource='controller' AND s.run_id=? AND s.epoch=? AND s.expires=? AND w.item_id=?
 AND NOT EXISTS(SELECT 1 FROM revocations WHERE policy_hash=?)`, r.ID, l.Epoch, r.LeaseUntil, r.Item.Ref.Key(), r.Profile.Policy).Scan(&valid)
	if e != nil {
		return e
	}
	if valid != 1 {
		return domain.ErrStale
	}
	if ok, e := t.dependencies(r); e != nil {
		return e
	} else if !ok {
		return domain.ErrStale
	}
	if ok, e := t.granted(r, n.ID); e != nil {
		return e
	} else if !ok {
		return domain.ErrStale
	}
	return nil
}

func (s *DB) Renew(ctx context.Context, l Lease, d time.Duration) error {
	if d < time.Second || d > time.Hour {
		return domain.ErrInvalid
	}
	return s.write(ctx, func(t *transaction) error {
		r, e := t.check(l.Run.ID, l.Node.ID, l.Epoch)
		if e != nil {
			return e
		}
		r.LeaseUntil = min(t.now+int64(d/time.Second), r.Deadline)
		if e = t.exec("UPDATE slots SET expires=? WHERE run_id=? AND epoch=?", r.LeaseUntil, r.ID, r.Epoch); e != nil {
			return e
		}
		return t.save(r, l.Node.ID, "renewed")
	})
}

type Outcome struct {
	Watch                    *Watch
	Children                 []Child
	Links                    map[string]string
	Manifest, Action, Reason string
	BackoffSeconds           int64
	Tokens                   *int64
	Quota                    bool
}

func (t *transaction) finish(r *Run, n workflow.Node, result Outcome) error {
	if result.Manifest != "" && !domain.Digest(result.Manifest) {
		return domain.ErrInvalid
	}
	var budget domain.Usage
	if n.Kind == "agent" || result.Action == "rework" {
		totals, e := t.budget(t.ctx, t.tx, r.Item.Ref)
		if e != nil {
			return e
		}
		budget = totals.meter()
	}
	if n.Kind == "agent" {
		budget.Settle(result.Tokens)
		r.Usage.Settle(result.Tokens)
		if result.Quota {
			r.Usage.QuotaStopped = true
		}
	}
	if result.Reason != "" && !domain.ID(result.Reason) {
		return domain.ErrInvalid
	}
	if result.Action == "ok" && result.Manifest == "" {
		return domain.ErrInvalid
	}
	rec := r.Records[n.ID]
	rec.State = "succeeded"
	rec.Output = result.Manifest
	r.State = "queued"
	r.Reason = result.Reason
	action := result.Action
	if result.Quota {
		action = "blocked"
		r.Reason = "quota"
	}
	// Unknown metering cannot authorize progress. Preserve the original
	// stop cause, especially quota, approval and uncertain-turn reconciliation.
	if n.Kind == "agent" && !slices.Contains([]string{"blocked", "failed", "reconcile", "incident"}, action) && r.Workflow.Defaults.Budget.Tokens != nil && (budget.Unknown || budget.Tokens != nil && *budget.Tokens > *r.Workflow.Defaults.Budget.Tokens) {
		action = "blocked"
		r.Reason = "token_budget"
	}
	if r.Workflow.Mode == "pilot" && !slices.Contains([]string{"ok", "blocked", "failed", "reconcile"}, action) {
		return domain.ErrDenied
	}
	switch action {
	case "ok":
		switch n.ID {
		case "split":
			if r.Workflow.Mode != "fixture" {
				if err := t.linkChildren(r, result.Children, result.Links); err != nil {
					return err
				}
			} else if e := t.createChildren(r, result.Children); e != nil {
				return e
			}
		case "qa_execute":
			if r.Workflow.Mode == "pilot" {
				r.State = "pilot_verified"
			}
		case "verify_staging":
			if r.Workflow.Mode == "fixture" {
				r.State = "fixture_verified"
			} else if r.Workflow.Mode == "preview" {
				r.State = "staging_verified"
			}
		case "verify_production":
			r.State = "prod_verified"
		case "investigate":
			r.State = "report_delivered"
		case "verify_rollback":
			if r.Route != "rollback" || r.Workflow.Mode != "production" {
				return domain.ErrDenied
			}
			r.State = "rolled_back"
		}
	case "split", "investigate", "reject", "duplicate":
		if n.ID != "triage" || result.Manifest == "" {
			return domain.ErrInvalid
		}
		if action == "split" || action == "investigate" {
			r.Route = action
		} else if action == "reject" {
			r.State = "rejected"
		} else {
			r.State = "duplicate"
		}
	case "rollback":
		if n.ID != "verify_production" || result.Manifest == "" || r.Workflow.Mode != "production" {
			return domain.ErrInvalid
		}
		r.Route = "rollback"
	case "rework":
		if !slices.Contains([]string{"qa_execute", "review", "ci"}, n.ID) || result.Manifest == "" {
			return domain.ErrInvalid
		}
		rec.State = "failed"
		if budget.Rework >= r.Workflow.Defaults.Budget.Rework {
			r.State = "blocked"
			r.Reason = "rework_limit"
		} else {
			r.Usage.Rework++
			r.Findings = result.Manifest
			for _, step := range r.Workflow.Nodes[4:] {
				delete(r.Records, step.ID)
			}
		}
	case "retry":
		if result.BackoffSeconds < 0 || result.BackoffSeconds > 3600 {
			return domain.ErrInvalid
		}
		rec.State = "retry"
		if rec.Tries >= 3 || (n.ID == "ci" || n.ID == "merge" || n.ID == "post_merge_ci") && rec.Tries >= 2 {
			r.State = "blocked"
			r.Reason = "retry_limit"
		} else {
			r.RetryAt = t.now + max(result.BackoffSeconds, int64(10<<(rec.Tries-1))+r.Epoch%4)
		}
	case "blocked", "incident", "failed", "reconcile":
		rec.State = action
		r.State = action
	case "event":
		if n.Kind != "check" && ((n.ID != "merge" && n.ID != "build") || result.Watch == nil) || !domain.ID(result.Reason) {
			return domain.ErrInvalid
		}
		if result.Watch != nil {
			rec.Tries--
		}
		rec.State = "waiting"
	default:
		return domain.ErrInvalid
	}
	if e := t.release(r, rec.State); e != nil {
		return e
	}
	if action != "rework" || r.State == "blocked" {
		r.Records[n.ID] = rec
	} else {
		delete(r.Records, n.ID)
	}
	if e := t.exec("UPDATE attempts SET manifest=? WHERE run_id=? AND epoch=?", result.Manifest, r.ID, r.Epoch); e != nil {
		return e
	}
	if action == "event" {
		return t.wait(r, n, result.Reason, result.Watch)
	}
	return t.save(r, n.ID, action)
}
func (s *DB) Complete(ctx context.Context, l Lease, o Outcome) error {
	return s.write(ctx, func(t *transaction) error {
		r, e := t.check(l.Run.ID, l.Node.ID, l.Epoch)
		if e != nil {
			return e
		}
		n, e := r.Next()
		if e != nil || n.ID != l.Node.ID || l.Input != r.Input(n) {
			return domain.ErrStale
		}
		var pending int
		if e = t.row("SELECT COUNT(*) FROM operations WHERE run_id=? AND state='started'", r.ID).Scan(&pending); e != nil {
			return e
		}
		if pending == 0 && n.Kind == "deploy" && r.Workflow.Mode != "fixture" && o.Action == "ok" {
			var proof string
			if e = t.row("SELECT receipt FROM operations WHERE run_id=? AND node=? AND op_key=? AND state='confirmed'", r.ID, n.ID, l.Key()).Scan(&proof); e != nil || !domain.Digest(proof) {
				return domain.ErrDenied
			}
		}
		if pending > 0 {
			o.Action = "reconcile"
			o.Reason = "unknown_effect"
		}
		return t.finish(r, n, o)
	})
}
