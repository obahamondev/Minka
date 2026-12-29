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
}

// Decide is called only by an authenticated operator boundary. The event
// inbox prevents a replay from granting a different wait.
func (s *DB) Decide(ctx context.Context, d Decision) error {
	if !domain.ID(d.Actor) || !domain.ID(d.Delivery) || !domain.Digest(d.Subject) {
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
		if d.Actor == "fixture" && r.Workflow.Mode != "fixture" {
			return domain.ErrDenied
		}
		decision := "denied"
		if d.Allow {
			decision = "approved"
		}
		if e = t.exec("INSERT INTO grants VALUES(?,?,?,?,?,?,?)", w.Subject, r.ID, n.ID, d.Actor, decision, t.now, w.Expires); e != nil {
			return e
		}
		if !d.Allow {
			return t.stop(r, "rejected", "denied")
		}
		r.Records[n.ID] = Record{Input: r.Input(n), Output: w.Subject, State: "succeeded"}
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
	var count int
	e := t.row("SELECT COUNT(*) FROM grants WHERE run_id=? AND node=? AND subject=? AND decision='approved' AND expires>?", r.ID, gate, r.Records[gate].Output, t.now).Scan(&count)
	return count == 1, e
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

// Queue returns at most limit dispatch candidates. Older tickets gain a
// priority level per five minutes. The claim transaction rechecks all guards.
func (s *DB) Queue(ctx context.Context, now int64, limit int) ([]string, error) {
	if limit < 1 || limit > 100 {
		return nil, domain.ErrInvalid
	}
	// Extract eligibility before applying the page limit. A backlog of
	// approval waits must not starve a newly admitted item.
	eligible := "json_extract(snapshot,'$.RetryAt') <= ? AND (json_extract(snapshot,'$.Wait.Expires') IS NULL OR json_extract(snapshot,'$.Wait.Expires') <= ?)"
	if s.pg {
		eligible = "(snapshot::jsonb->>'RetryAt')::bigint <= ? AND COALESCE((snapshot::jsonb->'Wait'->>'Expires')::bigint,0) <= ?"
	}
	q := "SELECT id FROM runs WHERE state IN ('queued','running','waiting') AND " + eligible + " ORDER BY CASE WHEN state='waiting' THEN 1 ELSE 0 END,priority - ((? - created)/300),created,id LIMIT ?"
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
