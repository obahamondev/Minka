package store

import (
	"context"
	"github.com/obahamondev/Minka/internal/domain"
)

func TrackerTarget(binding string) string { return domain.Key("tracker", binding) }
func outboxTarget(r *Run, event string) string {
	// Metering changes the ledger version, never the ticket status.
	if event == "cost_settled" || event == "inspected" {
		return "audit"
	}
	if r.Workflow.Mode == "fixture" || r.Workflow.Mode == "pilot" || r.Profile.Target == "inbox" {
		return "audit"
	}
	switch r.State {
	case "blocked", "waiting", "staging_verified", "prod_verified", "incident", "rolled_back", "report_delivered", "canceled":
		return TrackerTarget(r.Item.Binding)
	}
	return "audit"
}

// CloseProduction requires a durable tracker receipt tied to the exact
// verification transition. A stale update cannot close a different revision.
func (s *DB) CloseProduction(ctx context.Context, id, key string) error {
	return s.write(ctx, func(t *transaction) error { return t.closeProduction(id, key) })
}
func (t *transaction) closeProduction(id, key string) error {
	r, e := t.load(id)
	if e != nil {
		return e
	}
	if r.Workflow.Mode != "production" || r.State != "prod_verified" && r.State != "done" || r.Records["verify_production"].State != "succeeded" || r.Records["production"].State != "succeeded" {
		return domain.ErrDenied
	}
	var proof string
	e = t.row(`SELECT o.receipt FROM outbox o JOIN state_events e ON e.seq=o.seq JOIN work_items w ON w.current_run=e.run_id
 WHERE o.op_key=? AND o.target=? AND o.state='sent' AND e.run_id=? AND e.state='prod_verified' AND e.event='ok' AND e.node='verify_production' AND e.epoch=?`, key, TrackerTarget(r.Item.Binding), r.ID, r.Records["verify_production"].Epoch).Scan(&proof)
	if e != nil || !domain.Digest(proof) {
		return domain.ErrStale
	}
	if r.State == "done" {
		return nil
	}
	r.State = "done"
	return t.save(r, "verify_production", "tracker_synced")
}

// NoticeCurrent permits only the latest status on the current ticket.
// Later accounting entries in the audit channel do not supersede it.
func (s *DB) NoticeCurrent(ctx context.Context, n Notice) (bool, error) {
	if n.Key != domain.Key(n.Run, n.Event.Version) {
		return false, domain.ErrInvalid
	}
	var count int
	err := s.db.QueryRowContext(ctx, s.bind(`SELECT COUNT(*) FROM outbox o JOIN state_events e ON e.seq=o.seq
JOIN runs r ON r.id=e.run_id JOIN work_items w ON w.current_run=r.id
WHERE o.target=? AND o.op_key=? AND o.state='unknown' AND e.run_id=? AND e.state=? AND e.state=r.state
AND NOT EXISTS(SELECT 1 FROM state_events later JOIN outbox b ON b.seq=later.seq WHERE later.run_id=e.run_id AND later.version>e.version AND b.target=o.target)`), n.Target, n.Key, n.Run, n.Event.State).Scan(&count)
	return count == 1, err
}

// PendingNotice is a read, never a second take. The operation identity
// remains bound to a specific revision, transition and tracker.
func (s *DB) PendingNotice(ctx context.Context, target, key string) (Notice, error) {
	var n Notice
	if !domain.Digest(key) || !domain.Digest(target) {
		return n, domain.ErrInvalid
	}
	e := s.db.QueryRowContext(ctx, s.bind(`SELECT o.op_key,o.target,e.run_id,e.seq,e.version,e.epoch,e.occurred,e.node,e.event,e.state
FROM outbox o JOIN state_events e ON e.seq=o.seq WHERE o.target=? AND o.op_key=? AND o.state='unknown'`), target, key).Scan(&n.Key, &n.Target, &n.Run, &n.Event.Seq, &n.Event.Version, &n.Event.Epoch, &n.Event.Time, &n.Event.Node, &n.Event.Event, &n.Event.State)
	return n, e
}

// ConfirmNotice makes the final verified tracker receipt and the "done"
// transition atomic. A crash cannot strand a sent notice before completion.
func (s *DB) ConfirmNotice(ctx context.Context, n Notice, ref string) error {
	if n.Key != domain.Key(n.Run, n.Event.Version) || !domain.ID(ref) {
		return domain.ErrInvalid
	}
	return s.write(ctx, func(t *transaction) error {
		r, e := t.load(n.Run)
		if e != nil {
			return e
		}
		if n.Target != TrackerTarget(r.Item.Binding) || r.Profile.Target == "inbox" || r.Workflow.Mode == "fixture" || r.Workflow.Mode == "pilot" {
			return domain.ErrDenied
		}
		var actual Event
		var state, prior string
		if e = t.row(`SELECT e.seq,e.version,e.epoch,e.occurred,e.node,e.event,e.state,o.state,o.receipt
FROM outbox o JOIN state_events e ON e.seq=o.seq WHERE o.target=? AND o.op_key=? AND e.run_id=?`, n.Target, n.Key, n.Run).Scan(&actual.Seq, &actual.Version, &actual.Epoch, &actual.Time, &actual.Node, &actual.Event, &actual.State, &state, &prior); e != nil {
			return e
		}
		if n.Event != actual {
			return domain.ErrStale
		}
		proof := domain.Key(r.Item.Binding, n.Key, ref)
		if state == "sent" && prior == proof {
			return nil
		}
		if state != "unknown" {
			return domain.ErrConflict
		}
		if e = t.exec("UPDATE outbox SET state='sent',receipt=? WHERE op_key=?", proof, n.Key); e != nil {
			return e
		}
		if n.Event.State == "prod_verified" && n.Event.Node == "verify_production" && n.Event.Event == "ok" && r.Records["verify_production"].Epoch == n.Event.Epoch && r.State == "prod_verified" {
			var current string
			if e = t.row("SELECT current_run FROM work_items WHERE item_id=?", r.Item.Ref.Key()).Scan(&current); e != nil {
				return e
			}
			if current == r.ID {
				return t.closeProduction(r.ID, n.Key)
			}
		}
		return nil
	})
}

// Uncertain reports operations for which a process disappeared or a response
// was lost. Reconciliation is explicit and must supply an external proof.
func (s *DB) Uncertain(ctx context.Context, target string) ([]string, error) {
	rows, e := s.db.QueryContext(ctx, s.bind("SELECT op_key FROM outbox WHERE state='unknown' AND target=? ORDER BY seq"), target)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var keys []string
	for rows.Next() {
		var k string
		if e = rows.Scan(&k); e != nil {
			return nil, e
		}
		keys = append(keys, k)
	}
	return keys, rows.Err()
}
