package store

import (
	"context"
	"database/sql"
	"errors"
	"github.com/obahamondev/Minka/internal/domain"
	"strings"
	"time"
	"unicode/utf8"
)

// PollLease is separate from the worker slot. The network call is always
// outside a SQL transaction and the cursor advances after a whole page.
type PollLease struct {
	Binding, Policy, Cursor string
	Epoch                   int64
}

func validCursor(cursor string) bool {
	return len(cursor) <= 1024 && utf8.ValidString(cursor) && !strings.ContainsAny(cursor, "\x00\n\r") && !domain.Sensitive([]byte(cursor))
}

func (t *transaction) pinBinding(id, policy string) error {
	if !domain.ID(id) || !domain.Digest(policy) {
		return domain.ErrInvalid
	}
	var prior string
	e := t.row("SELECT policy_hash FROM tracker_bindings WHERE binding=?", id).Scan(&prior)
	if e == nil {
		if prior != policy {
			return domain.ErrDenied
		}
		return nil
	}
	if !errors.Is(e, sql.ErrNoRows) {
		return e
	}
	// A version 3 database may already have work from a configured binding.
	path := "json_extract(r.snapshot,'$.Profile.Policy')"
	if t.pg {
		path = "r.snapshot::jsonb->'Profile'->>'Policy'"
	}
	var mismatched int
	if e = t.row("SELECT COUNT(*) FROM work_items w JOIN runs r ON w.current_run=r.id WHERE w.binding=? AND COALESCE("+path+",'')<>?", id, policy).Scan(&mismatched); e != nil {
		return e
	}
	if mismatched != 0 {
		return domain.ErrDenied
	}
	return t.exec("INSERT INTO tracker_bindings(binding,policy_hash) VALUES(?,?)", id, policy)
}
func (s *DB) PinBinding(ctx context.Context, id, policy string) error {
	return s.write(ctx, func(t *transaction) error { return t.pinBinding(id, policy) })
}

func (s *DB) StartPoll(ctx context.Context, id, policy, initial string) (PollLease, error) {
	var lease PollLease
	if !validCursor(initial) {
		return lease, domain.ErrInvalid
	}
	e := s.write(ctx, func(t *transaction) error {
		if e := t.pinBinding(id, policy); e != nil {
			return e
		}
		var expires, retry int64
		lease.Binding, lease.Policy = id, policy
		if e := t.row("SELECT cursor_value,epoch,expires,retry_at FROM tracker_bindings WHERE binding=?", id).Scan(&lease.Cursor, &lease.Epoch, &expires, &retry); e != nil {
			return e
		}
		if expires > t.now {
			return domain.ErrBusy
		}
		if retry > t.now {
			return domain.ErrWait
		}
		if lease.Epoch == 0 {
			lease.Cursor = initial
		}
		if !validCursor(lease.Cursor) {
			return domain.ErrCorrupt
		}
		if initial != "" && initial != lease.Cursor {
			return domain.ErrStale
		}
		lease.Epoch++
		return t.exec("UPDATE tracker_bindings SET cursor_value=?,epoch=?,expires=?,retry_at=0 WHERE binding=?", lease.Cursor, lease.Epoch, t.now+90, id)
	})
	if e != nil {
		return PollLease{}, e
	}
	return lease, nil
}

func (s *DB) FinishPoll(ctx context.Context, l PollLease, next string, delay time.Duration) error {
	if !validCursor(next) || delay < 0 || delay > 0 && l.Cursor != next {
		return domain.ErrInvalid
	}
	return s.write(ctx, func(t *transaction) error {
		after := int64(0)
		if delay > 0 {
			// Database clocks have second resolution. Round up and account
			// for the partial second already elapsed, without overflowing.
			after = t.now + int64((delay-1)/time.Second) + 2
		}
		result, e := t.tx.ExecContext(ctx, t.bind("UPDATE tracker_bindings SET cursor_value=?,expires=0,retry_at=? WHERE binding=? AND policy_hash=? AND epoch=? AND expires>? AND cursor_value=?"), next, after, l.Binding, l.Policy, l.Epoch, t.now, l.Cursor)
		if e != nil {
			return e
		}
		if count, e := result.RowsAffected(); e != nil || count != 1 {
			return domain.ErrStale
		}
		return nil
	})
}
