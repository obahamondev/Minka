package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/obahamondev/Minka/internal/domain"
	"os"
	"path/filepath"
)

// ReserveCost is called before a billable operation. Unknown estimates
// cannot pass even a positive ceiling. Unknown outcomes retain the hold.
func (s *DB) ReserveCost(ctx context.Context, l Lease, quote *int64) error {
	if quote == nil || *quote < 0 {
		return domain.ErrBudget
	}
	return s.write(ctx, func(t *transaction) error {
		r, e := t.check(l.Run.ID, l.Node.ID, l.Epoch)
		if e != nil {
			return e
		}
		if r.Records[l.Node.ID].Input != l.Input {
			return domain.ErrStale
		}
		var existing int64
		e = t.row("SELECT reserved FROM cost_holds WHERE op_key=?", l.Key()).Scan(&existing)
		if e == nil {
			if existing != *quote {
				return domain.ErrConflict
			}
			return nil
		}
		if !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		limit := r.Workflow.Defaults.Budget.Spend * 1_000_000
		totals, e := t.budget(ctx, t.tx, r.Item.Ref)
		if e != nil {
			return e
		}
		if *quote > totals.available(limit) {
			return domain.ErrBudget
		}
		if e = t.exec("INSERT INTO cost_holds(op_key,run_id,reserved) VALUES(?,?,?)", l.Key(), r.ID, *quote); e != nil {
			return e
		}
		r.Usage.ReservedMicros += *quote
		return t.save(r, l.Node.ID, "cost_reserved")
	})
}
func (s *DB) SettleCost(ctx context.Context, op string, micros int64, receipt string) error {
	if micros < 0 || micros > 1_000_000_000_000_000 || !domain.Digest(receipt) {
		return domain.ErrInvalid
	}
	return s.write(ctx, func(t *transaction) error {
		var id, proof string
		var reserved int64
		var prior sql.NullInt64
		if e := t.row("SELECT run_id,reserved,settled,receipt FROM cost_holds WHERE op_key=?", op).Scan(&id, &reserved, &prior, &proof); e != nil {
			return e
		}
		if prior.Valid {
			if prior.Int64 != micros || proof != receipt {
				return domain.ErrConflict
			}
			return nil
		}
		r, e := t.load(id)
		if e != nil {
			return e
		}
		if e = t.exec("UPDATE cost_holds SET settled=?,receipt=? WHERE op_key=?", micros, receipt, op); e != nil {
			return e
		}
		r.Usage.ReservedMicros -= reserved
		r.Usage.SpentMicros += micros
		if micros > reserved && !r.Terminal() {
			return t.stop(r, "blocked", "cost_overrun")
		}
		return t.save(r, r.Active, "cost_settled")
	})
}

type Notice struct {
	Key, Target, Run string
	Event            Event
}

// Take records the unknown-outcome state before returning a notice.
// A crashed sender must inspect by key and call Acknowledge after proof.
func (s *DB) Take(ctx context.Context, target string) (Notice, error) {
	var n Notice
	e := s.write(ctx, func(t *transaction) error {
		e := t.row(`SELECT o.op_key,o.target,e.run_id,e.seq,e.version,e.epoch,e.occurred,e.node,e.event,e.state
 FROM outbox o JOIN state_events e ON e.seq=o.seq WHERE o.target=? AND o.state='pending' ORDER BY o.seq LIMIT 1`, target).Scan(&n.Key, &n.Target, &n.Run, &n.Event.Seq, &n.Event.Version, &n.Event.Epoch, &n.Event.Time, &n.Event.Node, &n.Event.Event, &n.Event.State)
		if e != nil {
			return e
		}
		return t.exec("UPDATE outbox SET state='unknown' WHERE op_key=?", n.Key)
	})
	return n, e
}
func (s *DB) Acknowledge(ctx context.Context, key, receipt string) error {
	if !domain.Digest(receipt) {
		return domain.ErrInvalid
	}
	return s.write(ctx, func(t *transaction) error {
		var state, prior string
		if e := t.row("SELECT state,receipt FROM outbox WHERE op_key=?", key).Scan(&state, &prior); e != nil {
			return e
		}
		if state == "sent" && receipt == prior {
			return nil
		}
		if state != "unknown" {
			return domain.ErrConflict
		}
		return t.exec("UPDATE outbox SET state='sent',receipt=? WHERE op_key=?", receipt, key)
	})
}
func (s *DB) List(ctx context.Context) ([]string, error) {
	rows, e := s.db.QueryContext(ctx, "SELECT id FROM runs ORDER BY created DESC,id")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			return nil, e
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// BackupLocal writes a portable SQLite snapshot before copying immutable
// blobs. It never overwrites a prior backup. A final marker identifies a
// complete copy. No live worker workspace is included.
func (s *DB) BackupLocal(ctx context.Context, dir, dest string) error {
	abs, e := outside(dir, dest)
	if e != nil {
		return e
	}
	if e = os.Mkdir(abs, 0700); e != nil {
		return e
	}
	target := filepath.Join(abs, "state.sqlite")
	if s.pg {
		e = s.exportView(ctx, target)
	} else {
		_, e = s.db.ExecContext(ctx, "VACUUM INTO ?", target)
	}
	if e != nil {
		return e
	}
	if e = os.Chmod(target, 0600); e != nil {
		return e
	}
	if e = copyObjects(ctx, dir, abs); e != nil {
		return e
	}
	if e = sealBackup(ctx, abs); e != nil {
		return e
	}
	return syncDir(filepath.Dir(abs))
}
