package store

import (
	"context"
	"database/sql"
	"errors"
	"github.com/obahamondev/Minka/internal/domain"
)

type Decision struct {
	Run, Subject, Actor, Delivery string
	Allow                         bool
	Changes                       string `json:",omitempty"`
}

// Decide is called only by an authenticated operator boundary. The event
// inbox prevents a replay from granting a different wait.
func (s *DB) Decide(ctx context.Context, d Decision) error {
	if !domain.Digest(d.Run) || !domain.ID(d.Actor) || !domain.ID(d.Delivery) || !domain.Digest(d.Subject) || d.Changes != "" && (d.Allow || !domain.Digest(d.Changes)) {
		return domain.ErrInvalid
	}
	return s.write(ctx, func(t *transaction) error {
		_, dup, e := t.inbox("approval:"+d.Actor, d.Delivery, domain.Key(d), d.Run)
		if e != nil || dup {
			return e
		}
		r, e := t.load(d.Run)
		if e != nil {
			return e
		}
		w := r.Wait
		if w == nil || w.Subject != d.Subject || w.Expires <= t.now || w.Kind != w.Node || w.Node == "children" {
			return domain.ErrStale
		}
		n, e := r.Next()
		if e != nil || n.Kind != "wait" || n.ID != w.Node {
			return domain.ErrDenied
		}
		if !r.validGate(n, w) || r.State != "waiting" || r.Deadline <= t.now {
			return domain.ErrStale
		}
		if d.Actor == "fixture" && r.Workflow.Mode != "fixture" {
			return domain.ErrDenied
		}
		decision := "denied"
		if d.Changes != "" {
			decision = "changes_requested"
		}
		if d.Allow {
			decision = "approved"
		}
		if e = t.exec("INSERT INTO grants VALUES(?,?,?,?,?,?,?)", w.Subject, r.ID, n.ID, d.Actor, decision, t.now, w.Expires); e != nil {
			return e
		}
		if d.Changes != "" {
			r.ChangeRequest = d.Changes
			return t.stop(r, "blocked", decision)
		}
		if !d.Allow {
			return t.stop(r, "rejected", "denied")
		}
		r.Records[n.ID] = Record{Approval: w, Input: r.Input(n), Output: w.Subject, State: "succeeded"}
		r.State = "queued"
		r.Reason = ""
		r.Wait = nil
		return t.save(r, n.ID, decision)
	})
}
func (t *transaction) granted(r *Run, node string) (bool, error) {
	gate := map[string]string{"implement": "spec_gate", "merge": "ci_merge_gate", "production": "promotion_gate", "split": "split_gate"}[node]
	if gate == "" {
		return true, nil
	}
	rec := r.Records[gate]
	if rec.State != "succeeded" || rec.Epoch != 0 || rec.Approval == nil && r.Workflow.Mode != "fixture" {
		return false, nil
	}
	var expires int64
	e := t.row("SELECT expires FROM grants WHERE run_id=? AND node=? AND subject=? AND decision='approved' AND expires>?", r.ID, gate, rec.Output, t.now).Scan(&expires)
	if errors.Is(e, sql.ErrNoRows) {
		return false, nil
	}
	if e != nil {
		return false, e
	}
	if rec.Approval != nil {
		for _, n := range r.Nodes() {
			if n.ID == gate {
				return r.validGate(n, rec.Approval) && expires == rec.Approval.Expires && rec.Output == rec.Approval.Subject, nil
			}
		}
		return false, nil
	}
	return true, nil
}

// Wake releases a parked check for fresh inspection, never authorizes a gate.
func (s *DB) Wake(ctx context.Context, id, subject, source, delivery string) error {
	if !domain.ID(source) || !domain.ID(delivery) {
		return domain.ErrInvalid
	}
	return s.write(ctx, func(t *transaction) error {
		_, dup, e := t.inbox("wake:"+source, delivery, domain.Key(id, subject), id)
		if e != nil || dup {
			return e
		}
		r, e := t.load(id)
		if e != nil {
			return e
		}
		w := r.Wait
		if w == nil || w.Subject != subject || w.Expires <= t.now || w.Watch != nil || w.Kind != source || w.Kind == w.Node {
			return domain.ErrStale
		}
		r.Wait = nil
		r.State = "queued"
		r.Reason = ""
		return t.save(r, w.Node, "wake")
	})
}

// CheckOperation revalidates an already-journaled dispatch immediately
// before a privileged driver runs. It grants nothing to a stale lease.
func (s *DB) CheckOperation(ctx context.Context, l Lease, intent string) error {
	if l.Run == nil || !domain.Digest(intent) {
		return domain.ErrInvalid
	}
	return s.write(ctx, func(t *transaction) error {
		r, e := t.check(l.Run.ID, l.Node.ID, l.Epoch)
		if e != nil {
			return e
		}
		if r.Records[l.Node.ID].Input != l.Input {
			return domain.ErrStale
		}
		ok, e := t.granted(r, l.Node.ID)
		if e != nil {
			return e
		}
		if !ok {
			return domain.ErrStale
		}
		var pending int
		if e = t.row(`SELECT COUNT(*) FROM operations o JOIN cost_holds h ON h.op_key=o.op_key AND h.run_id=o.run_id
   WHERE o.run_id=? AND o.node=? AND o.op_key=? AND o.intent=? AND o.state='started' AND h.settled IS NULL`, r.ID, l.Node.ID, l.Key(), intent).Scan(&pending); e != nil {
			return e
		}
		if pending != 1 {
			return domain.ErrStale
		}
		return nil
	})
}

// BeginOperation is the last local fence before dispatch. A nonempty digest
// is a previously confirmed receipt. Unknown writes must be inspected.
func (s *DB) BeginOperation(ctx context.Context, l Lease, intent string) (string, error) {
	if !domain.Digest(intent) {
		return "", domain.ErrInvalid
	}
	var receipt string
	e := s.write(ctx, func(t *transaction) error {
		r, e := t.check(l.Run.ID, l.Node.ID, l.Epoch)
		if e != nil {
			return e
		}
		if r.Records[l.Node.ID].Input != l.Input {
			return domain.ErrStale
		}
		if ok, e := t.granted(r, l.Node.ID); e != nil {
			return e
		} else if !ok {
			return domain.ErrStale
		}
		if r.Workflow.Mode != "fixture" {
			var count int
			if e = t.row("SELECT COUNT(*) FROM cost_holds WHERE op_key=? AND run_id=?", l.Key(), r.ID).Scan(&count); e != nil {
				return e
			}
			if count != 1 {
				return domain.ErrBudget
			}
		}
		var prev, state string
		e = t.row("SELECT intent,state,receipt FROM operations WHERE op_key=?", l.Key()).Scan(&prev, &state, &receipt)
		if e == nil {
			if prev != intent {
				return domain.ErrConflict
			}
			if state == "confirmed" && domain.Digest(receipt) {
				return nil
			}
			return domain.ErrUnknown
		}
		if !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		if e = t.exec("INSERT INTO operations(op_key,run_id,node,intent,state) VALUES(?,?,?,?,'started')", l.Key(), r.ID, l.Node.ID, intent); e != nil {
			return e
		}
		return t.save(r, l.Node.ID, "dispatch")
	})
	return receipt, e
}
func (s *DB) Confirm(ctx context.Context, l Lease, receipt string) error {
	if !domain.Digest(receipt) {
		return domain.ErrInvalid
	}
	return s.write(ctx, func(t *transaction) error {
		r, e := t.check(l.Run.ID, l.Node.ID, l.Epoch)
		if e != nil {
			return e
		}
		res, e := t.tx.ExecContext(ctx, t.bind("UPDATE operations SET state='confirmed',receipt=? WHERE op_key=? AND run_id=? AND state='started'"), receipt, l.Key(), r.ID)
		if e != nil {
			return e
		}
		if n, e := res.RowsAffected(); e != nil || n != 1 {
			return domain.ErrStale
		}
		return t.save(r, l.Node.ID, "confirmed")
	})
}

type Pending struct{ Key, Run, Node, Intent string }

func (s *DB) Pending(ctx context.Context, id string) (Pending, error) {
	var p Pending
	e := s.db.QueryRowContext(ctx, s.bind("SELECT op_key,run_id,node,intent FROM operations WHERE run_id=? AND state='started' ORDER BY op_key LIMIT 1"), id).Scan(&p.Key, &p.Run, &p.Node, &p.Intent)
	return p, e
}

// Resolve accepts a verified provider lookup, never a naked retry request.
// Cancellation is preserved even when a late receipt is reconciled.
func (s *DB) Resolve(ctx context.Context, p Pending, receipt string) error {
	if !domain.Digest(receipt) {
		return domain.ErrInvalid
	}
	return s.write(ctx, func(t *transaction) error {
		r, e := t.load(p.Run)
		if e != nil {
			return e
		}
		if r.State != "reconcile" && !r.Terminal() {
			return domain.ErrDenied
		}
		res, e := t.tx.ExecContext(ctx, t.bind("UPDATE operations SET state='confirmed',receipt=? WHERE op_key=? AND run_id=? AND node=? AND intent=? AND state='started'"), receipt, p.Key, r.ID, p.Node, p.Intent)
		if e != nil {
			return e
		}
		if n, e := res.RowsAffected(); e != nil || n != 1 {
			return domain.ErrStale
		}
		if !r.Terminal() && r.Reason != "unknown_turn" {
			r.State = "queued"
			r.Reason = ""
		}
		return t.save(r, p.Node, "inspected")
	})
}

// Queue returns the admission view, including intake-only work. DispatchQueue
// removes unsupported profiles before LIMIT, so they cannot starve other work.
func (s *DB) Queue(ctx context.Context, now int64, limit int) ([]string, error) {
	return s.queue(ctx, now, limit, false, false)
}
func (s *DB) DispatchQueue(ctx context.Context, now int64, limit int, fixtureOnly bool) ([]string, error) {
	return s.queue(ctx, now, limit, true, fixtureOnly)
}
func (s *DB) queue(ctx context.Context, now int64, limit int, dispatch, fixtureOnly bool) ([]string, error) {
	if limit < 1 || limit > 100 {
		return nil, domain.ErrInvalid
	}
	// Dependency joins use the current, scoped native identity. A missing
	// item is a blocker. Claim repeats the checks inside its writer transaction.
	due := "json_extract(r.snapshot,'$.RetryAt')<=? AND COALESCE(json_extract(r.snapshot,'$.Wait.Expires'),0)<=?"
	mode := "json_extract(r.snapshot,'$.Workflow.Mode')"
	target := "json_extract(r.snapshot,'$.Profile.Target')"
	project := "json_extract(r.snapshot,'$.Item.project_id')"
	edges := `json_each(r.snapshot,'$.Item.blocked_by') AS d
 LEFT JOIN work_items w ON w.binding=json_extract(d.value,'$.binding_id') AND w.native=json_extract(d.value,'$.native_id')`
	if s.pg {
		due = "(r.snapshot::jsonb->>'RetryAt')::bigint<=? AND COALESCE((r.snapshot::jsonb->'Wait'->>'Expires')::bigint,0)<=?"
		mode = "(r.snapshot::jsonb->'Workflow'->>'Mode')"
		target = "(r.snapshot::jsonb->'Profile'->>'Target')"
		project = "(r.snapshot::jsonb->'Item'->>'project_id')"
		edges = `jsonb_array_elements(r.snapshot::jsonb->'Item'->'blocked_by') AS d(value)
 LEFT JOIN work_items w ON w.binding=(d.value->>'binding_id') AND w.native=(d.value->>'native_id')`
	}
	scope := ""
	if dispatch {
		scope += " AND " + target + "<>'inbox'"
	}
	if fixtureOnly {
		scope += " AND " + mode + "='fixture'"
	}
	q := `SELECT r.id FROM runs r WHERE r.state IN ('queued','running','waiting') AND ` + due + scope + `
 AND NOT EXISTS(SELECT 1 FROM ` + edges + `
 LEFT JOIN runs h ON h.id=w.current_run
 WHERE h.id IS NULL OR w.project<>` + project + ` OR NOT (
 h.state='done' OR (h.state='fixture_verified' AND ` + mode + `='fixture')
 OR (h.state='staging_verified' AND ` + mode + `='preview')))
 ORDER BY r.priority - ((? - r.created)/300),r.created,r.id LIMIT ?`
	rows, e := s.db.QueryContext(ctx, s.bind(q), now, now, now, limit)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			return nil, e
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
