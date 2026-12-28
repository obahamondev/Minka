package store

import (
	"context"
	"github.com/obahamondev/Minka/internal/domain"
)

func TrackerTarget(binding string) string { return domain.Key("tracker", binding) }
func outboxTarget(r *Run) string {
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
	return s.write(ctx, func(t *transaction) error {
		r, e := t.load(id)
		if e != nil {
			return e
		}
		if r.State == "done" {
			return nil
		}
		if r.Workflow.Mode != "production" || r.State != "prod_verified" || r.Records["verify_production"].State != "succeeded" || r.Records["production"].State != "succeeded" {
			return domain.ErrDenied
		}
		var proof string
		e = t.row(`SELECT o.receipt FROM outbox o JOIN state_events e ON e.seq=o.seq JOIN work_items w ON w.current_run=e.run_id
 WHERE o.op_key=? AND o.target=? AND o.state='sent' AND e.run_id=? AND e.state='prod_verified' AND e.version=?`, key, TrackerTarget(r.Item.Binding), r.ID, r.Version).Scan(&proof)
		if e != nil || !domain.Digest(proof) {
			return domain.ErrStale
		}
		r.State = "done"
		return t.save(r, "verify_production", "tracker_synced")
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
