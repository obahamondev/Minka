//go:build linux

package supervisor

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
)

const ledgerSchema = `
CREATE TABLE IF NOT EXISTS nonces(id TEXT PRIMARY KEY, expires INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS pilots(run TEXT PRIMARY KEY, ticket TEXT UNIQUE NOT NULL, pin TEXT NOT NULL, deadline INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS reviews(run TEXT PRIMARY KEY, delivery TEXT UNIQUE NOT NULL, decision TEXT NOT NULL, subject TEXT NOT NULL, allowed INTEGER NOT NULL, expiry INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS channels(id TEXT PRIMARY KEY, run TEXT NOT NULL, role TEXT NOT NULL, epoch INTEGER NOT NULL, state TEXT NOT NULL, UNIQUE(run,role));
CREATE UNIQUE INDEX IF NOT EXISTS one_active ON channels(state) WHERE state='reserved';
CREATE TABLE IF NOT EXISTS inspections(run TEXT NOT NULL, node TEXT NOT NULL, epoch INTEGER NOT NULL, candidate TEXT NOT NULL, identity TEXT NOT NULL, PRIMARY KEY(run,node));`

func openLedger(ctx context.Context, dir string) (*sql.DB, error) {
	if !private(dir, os.ModeDir) {
		return nil, domain.ErrDenied
	}
	path := filepath.Join(dir, "operator.sqlite")
	f, e := os.OpenFile(path, os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0600)
	if e != nil {
		return nil, domain.ErrDenied
	}
	f.Close()
	if !private(path, 0) {
		return nil, domain.ErrDenied
	}
	u := url.URL{Scheme: "file", Path: path, RawQuery: "_txlock=immediate&_busy_timeout=750&_synchronous=FULL&_journal_mode=DELETE"}
	db, e := sql.Open("sqlite3", u.String())
	if e != nil {
		return nil, domain.ErrDenied
	}
	db.SetMaxOpenConns(1)
	if _, e = db.ExecContext(ctx, ledgerSchema); e != nil {
		db.Close()
		return nil, domain.ErrDenied
	}
	return db, nil
}

// A reservation is durable before a process can start. On uncertain launch or
// lost termination evidence it remains occupied across crashes, even if the
// request nonce or the worker epoch changes.
func (o *Operator) record(ctx context.Context, r Request, g Grant, now int64) error {
	if g.Expires <= now || ctx.Err() != nil {
		return domain.ErrStale
	}
	tx, e := o.ledger.BeginTx(ctx, nil)
	if e != nil {
		return domain.ErrBusy
	}
	defer tx.Rollback()
	exec := func(q string, args ...any) bool { _, e := tx.ExecContext(ctx, q, args...); return e == nil }
	if !exec("DELETE FROM nonces WHERE expires<?", now) || !exec("INSERT INTO nonces VALUES(?,?)", domain.Key(r.Nonce), now+30) {
		return domain.ErrDenied
	}
	if r.Action == "probe" {
		return tx.Commit()
	}
	if r.Action == "preflight" {
		id := channelID(r)
		if !exec("INSERT INTO channels VALUES(?,?,'preflight',0,'reserved')", id, id) {
			return domain.ErrBusy
		}
		return tx.Commit()
	}
	pin := domain.Key(o.challenge(r).Installation, r.Policy)
	if r.Action == "admit" && !exec("INSERT INTO pilots VALUES(?,?,?,?) ON CONFLICT(run) DO NOTHING", g.Run, g.Ticket, pin, now+1800) {
		return domain.ErrDenied
	}
	var until int64
	if tx.QueryRowContext(ctx, "SELECT deadline FROM pilots WHERE run=? AND ticket=? AND pin=?", g.Run, g.Ticket, pin).Scan(&until) != nil || until < g.Expires {
		return domain.ErrStale
	}
	sealed := func(role string, before int64) bool {
		var count int
		e := tx.QueryRowContext(ctx, "SELECT count(*) FROM channels WHERE run=? AND role=? AND state='sealed' AND epoch<?", g.Run, role, before).Scan(&count)
		return e == nil && count == 1
	}
	approved := func() bool {
		var expires int64
		e := tx.QueryRowContext(ctx, "SELECT expiry FROM reviews WHERE run=? AND allowed=1 AND subject=?", g.Run, g.ApprovalSubject).Scan(&expires)
		return e == nil && expires >= g.Expires
	}
	switch r.Action {
	case "admit":
	case "decide":
		d := r.Decision
		if !sealed("spec", 1<<63-1) || !exec("INSERT INTO reviews VALUES(?,?,?,?,?,?) ON CONFLICT(run) DO NOTHING", g.Run, d.Delivery, domain.Key(*d), d.Subject, d.Allow, g.ReviewExpires) {
			return domain.ErrDenied
		}
		var expiry int64
		if tx.QueryRowContext(ctx, "SELECT expiry FROM reviews WHERE run=? AND decision=?", g.Run, domain.Key(*d)).Scan(&expiry) != nil || expiry != g.ReviewExpires || expiry <= now {
			return domain.ErrDenied
		}
	case "open":
		s := r.Scope
		if s.Role == "implement" && (!sealed("spec", s.Epoch) || !approved()) {
			return domain.ErrDenied
		}
		if !exec("INSERT INTO channels VALUES(?,?,?,?,'reserved')", channelID(r), g.Run, s.Role, s.Epoch) {
			return domain.ErrConflict
		}
	case "seal":
		var state string
		if tx.QueryRowContext(ctx, "SELECT state FROM channels WHERE run=? AND id=?", g.Run, channelID(r)).Scan(&state) != nil || (state != "stopped" && state != "sealed") {
			return domain.ErrUnknown
		}
	case "check":
		v := r.Check
		if !approved() || !sealed("implement", v.Epoch) {
			return domain.ErrDenied
		}
		candidate := domain.Key(v.Head, v.Source)
		if v.Node == "qa_execute" {
			var epoch int64
			if tx.QueryRowContext(ctx, "SELECT epoch FROM inspections WHERE run=? AND node='local_build' AND candidate=?", g.Run, candidate).Scan(&epoch) != nil || epoch >= v.Epoch {
				return domain.ErrDenied
			}
		}
		if !exec("INSERT INTO inspections VALUES(?,?,?,?,?)", g.Run, v.Node, v.Epoch, candidate, domain.Key(*v)) {
			return domain.ErrConflict
		}
	default:
		return domain.ErrDenied
	}
	return tx.Commit()
}

func channelID(r Request) string {
	if r.Scope == nil {
		return domain.Key("preflight", r.Nonce)
	}
	return domain.Key(*r.Scope)
}
func (o *Operator) stopped(r Request) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	query := "UPDATE channels SET state='stopped' WHERE id=? AND state='reserved'"
	if r.Action == "preflight" {
		query = "DELETE FROM channels WHERE id=? AND state='reserved'"
	}
	return o.one(ctx, query, channelID(r))
}
func (o *Operator) one(ctx context.Context, q, id string) error {
	result, e := o.ledger.ExecContext(ctx, q, id)
	if e != nil {
		return domain.ErrUnknown
	}
	n, e := result.RowsAffected()
	if e != nil || n != 1 {
		return domain.ErrUnknown
	}
	return nil
}
func (o *Operator) Seal(ctx context.Context, r Request) error {
	if _, ok := o.consume(r); !ok || r.Action != "seal" || r.Scope == nil {
		return domain.ErrDenied
	}
	return o.one(ctx, "UPDATE channels SET state='sealed' WHERE id=? AND state IN ('stopped','sealed')", channelID(r))
}
