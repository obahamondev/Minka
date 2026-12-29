package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/obahamondev/Minka/internal/domain"
)

// Expiry records the result of fencing one abandoned lease or wait. Recovery
// never contacts an agent, executes a command or decides an approval.
type Expiry struct {
	Run, Node, State, Reason string
	Epoch                    int64
}

func (t *transaction) expire(r *Run) error {
	if r.State != "running" || r.Active == "" || r.LeaseUntil > t.now {
		return domain.ErrCorrupt
	}
	var slotEpoch, expires int64
	e := t.row("SELECT epoch,expires FROM slots WHERE resource='controller' AND run_id=?", r.ID).Scan(&slotEpoch, &expires)
	if errors.Is(e, sql.ErrNoRows) || e == nil && (slotEpoch != r.Epoch || expires != r.LeaseUntil) {
		return domain.ErrCorrupt
	}
	if e != nil {
		return e
	}
	var effects, sessions int
	if e = t.row("SELECT COUNT(*) FROM operations WHERE run_id=? AND state IN ('started','unknown')", r.ID).Scan(&effects); e != nil {
		return e
	}
	if e = t.row("SELECT COUNT(*) FROM sessions WHERE run_id=? AND epoch=?", r.ID, r.Epoch).Scan(&sessions); e != nil {
		return e
	}
	node := r.Active
	if e = t.release(r, "expired"); e != nil {
		return e
	}
	switch {
	case sessions > 0:
		// A provider may have accepted the request after the thread checkpoint
		// but before the turn ID reached us. Never replay that call implicitly.
		r.Usage.Settle(nil)
		r.State, r.Reason = "reconcile", "unknown_turn"
	case effects > 0:
		r.State, r.Reason = "reconcile", "unknown_effect"
	case r.Route == "rollback" && r.Deadline <= t.now:
		r.State, r.Reason = "incident", "recovery_timeout"
	case r.Deadline <= t.now:
		r.State, r.Reason = "blocked", "deadline"
	default:
		r.State, r.Reason = "queued", "expired"
	}
	return t.save(r, node, "expired")
}

// Recover is a bounded maintenance pass. Eligibility and expiry use the same
// database clock and writer lock as Claim, Renew and Decide.
func (s *DB) Recover(ctx context.Context, limit int) ([]Expiry, error) {
	if limit < 1 || limit > 100 {
		return nil, domain.ErrInvalid
	}
	changes := []Expiry{}
	e := s.write(ctx, func(t *transaction) error {
		overdue := "json_extract(snapshot,'$.Deadline')<=? OR json_extract(snapshot,'$.Wait.Expires')<=? OR json_extract(snapshot,'$.Wait.InspectAt')<=?"
		if s.pg {
			overdue = "(snapshot::jsonb->>'Deadline')::bigint<=? OR (snapshot::jsonb->'Wait'->>'Expires')::bigint<=? OR (snapshot::jsonb->'Wait'->>'InspectAt')::bigint<=?"
		}
		q := "SELECT id FROM runs WHERE (state='running' AND id IN (SELECT run_id FROM slots WHERE expires<=?)) OR (state IN ('waiting','queued') AND (" + overdue + ")) ORDER BY CASE WHEN state='running' THEN 0 ELSE 1 END,created,id LIMIT ?"
		rows, err := t.tx.QueryContext(ctx, t.bind(q), t.now, t.now, t.now, t.now, limit)
		if err != nil {
			return err
		}
		var ids []string
		for rows.Next() {
			var id string
			if err = rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, id)
		}
		rows.Close()
		if err = rows.Err(); err != nil {
			return err
		}
		for _, id := range ids {
			r, err := t.load(id)
			if err != nil {
				return err
			}
			node := r.Active
			if r.Wait != nil {
				node = r.Wait.Node
			}
			switch {
			case r.State == "running":
				err = t.expire(r)
			case r.Route == "rollback" && (r.Deadline <= t.now || r.Wait != nil && r.Wait.Expires <= t.now):
				err = t.stop(r, "incident", "recovery_timeout")
			case r.Deadline <= t.now:
				err = t.stop(r, "blocked", "deadline")
			case r.Wait != nil && r.Wait.Expires <= t.now:
				err = t.stop(r, "blocked", "wait_expired")
			case r.Wait != nil && r.Wait.Watch != nil && r.Wait.Watch.valid(node) && r.Wait.Kind == "source_signal" && r.Wait.InspectAt > 0 && r.Wait.InspectAt <= t.now:
				r.Wait = nil
				r.State, r.Reason = "queued", "inspection_due"
				err = t.save(r, node, "inspection_due")
			default:
				return domain.ErrCorrupt
			}
			if err != nil {
				return err
			}
			changes = append(changes, Expiry{r.ID, node, r.State, r.Reason, r.Epoch})
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	return changes, nil
}
