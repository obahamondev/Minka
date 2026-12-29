// Package store implements serialized control-plane transactions. A
// versioned run snapshot owns node states and budgets. The ledger, outbox,
// attempts, operations and grants are independently queryable.
package store

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	_ "github.com/lib/pq"
	_ "github.com/mattn/go-sqlite3"
	"github.com/obahamondev/Minka/internal/domain"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

//go:embed schema.sql
var schema string

type DB struct {
	db *sql.DB
	pg bool
}

func SQLite(ctx context.Context, path string) (*DB, error) {
	abs, e := filepath.Abs(path)
	if e != nil {
		return nil, e
	}
	if e = os.MkdirAll(filepath.Dir(abs), 0700); e != nil {
		return nil, e
	}
	f, e := os.OpenFile(abs, os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0600)
	if e != nil {
		return nil, e
	}
	info, e := f.Stat()
	f.Close()
	if e != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Sys().(*syscall.Stat_t).Nlink != 1 || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return nil, domain.ErrDenied
	}
	u := url.URL{Scheme: "file", Path: abs, RawQuery: "_foreign_keys=on&_journal_mode=WAL&_synchronous=FULL&_busy_timeout=5000&_txlock=immediate"}
	return open(ctx, "sqlite3", u.String())
}
func Postgres(ctx context.Context, dsn string) (*DB, error) {
	u, e := url.Parse(dsn)
	if e != nil || !validPostgres(u) {
		return nil, domain.ErrDenied
	}
	return open(ctx, "postgres", dsn)
}
func open(ctx context.Context, driver, dsn string) (*DB, error) {
	db, e := sql.Open(driver, dsn)
	if e != nil {
		return nil, e
	}
	s := &DB{db, driver == "postgres"}
	db.SetMaxOpenConns(4)
	if !s.pg {
		db.SetMaxOpenConns(1)
	}
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		db.Close()
		return nil, errors.New("database connection failed")
	}
	defer tx.Rollback()
	_, e = tx.ExecContext(ctx, schema)
	if e == nil {
		var v int
		e = tx.QueryRowContext(ctx, "SELECT MAX(version) FROM schema_version").Scan(&v)
		if v != 5 {
			e = domain.ErrInvalid
		}
	}
	if e == nil {
		e = tx.Commit()
	}
	if e != nil {
		tx.Rollback()
		db.Close()
		return nil, e
	}
	return s, nil
}
func (s *DB) Close() error { return s.db.Close() }
func (s *DB) bind(q string) string {
	if !s.pg {
		return q
	}
	var b strings.Builder
	counter := 0
	for _, ch := range q {
		if ch == '?' {
			counter++
			fmt.Fprintf(&b, "$%d", counter)
		} else {
			b.WriteRune(ch)
		}
	}
	return b.String()
}

type transaction struct {
	*DB
	tx  *sql.Tx
	ctx context.Context
	now int64
}

func (t *transaction) exec(q string, args ...any) error {
	_, e := t.tx.ExecContext(t.ctx, t.bind(q), args...)
	return e
}
func (t *transaction) row(q string, args ...any) *sql.Row {
	return t.tx.QueryRowContext(t.ctx, t.bind(q), args...)
}
func (s *DB) write(ctx context.Context, fn func(*transaction) error) error {
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	t := &transaction{s, tx, ctx, 0}
	// One pilot controller slot. PostgreSQL serializes writers on this row.
	if e = t.exec("UPDATE controller_lock SET seq=seq WHERE id=1"); e != nil {
		return e
	}
	clock := "SELECT unixepoch()"
	if s.pg {
		clock = "SELECT FLOOR(EXTRACT(EPOCH FROM clock_timestamp()))::bigint"
	}
	if e = t.row(clock).Scan(&t.now); e != nil {
		return e
	}
	if e = fn(t); e != nil {
		return e
	}
	return tx.Commit()
}
func decode(row *sql.Row) (*Run, error) {
	var raw string
	if e := row.Scan(&raw); e != nil {
		return nil, e
	}
	return decodeSnapshot([]byte(raw))
}
func decodeSnapshot(raw []byte) (*Run, error) {
	var r Run
	if e := json.Unmarshal(raw, &r); e != nil {
		return nil, domain.ErrCorrupt
	}
	if !r.pinned() {
		return nil, domain.ErrCorrupt
	}
	return &r, nil
}
func (t *transaction) load(id string) (*Run, error) {
	return decode(t.row("SELECT snapshot FROM runs WHERE id=?", id))
}
func (s *DB) Load(ctx context.Context, id string) (*Run, error) {
	return decode(s.db.QueryRowContext(ctx, s.bind("SELECT snapshot FROM runs WHERE id=?"), id))
}

type Event struct {
	Seq, Version, Epoch, Time int64
	Node, Event, State        string
}

func (s *DB) Events(ctx context.Context, id string) ([]Event, error) {
	return s.events(ctx, s.db, id)
}
func (s *DB) events(ctx context.Context, src snapshotReader, id string) ([]Event, error) {
	rows, e := src.QueryContext(ctx, s.bind("SELECT seq,version,epoch,occurred,node,event,state FROM state_events WHERE run_id=? ORDER BY seq"), id)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var events []Event
	for rows.Next() {
		var v Event
		if e = rows.Scan(&v.Seq, &v.Version, &v.Epoch, &v.Time, &v.Node, &v.Event, &v.State); e != nil {
			return nil, e
		}
		events = append(events, v)
	}
	return events, rows.Err()
}

// save is the only path that writes a snapshot. No transition can commit
// without both a monotonic audit record and its corresponding outbox intent.
func (t *transaction) save(r *Run, node, event string) error {
	if !domain.ID(event) || !r.pinned() {
		return domain.ErrInvalid
	}
	r.Version++
	b, e := json.Marshal(r)
	if e != nil {
		return e
	}
	if r.Version == 1 {
		priority := 3
		if r.Item.Priority != nil {
			priority = *r.Item.Priority
		}
		e = t.exec("INSERT INTO runs(id,item_id,state,priority,created,version,snapshot) VALUES(?,?,?,?,?,?,?)", r.ID, r.Item.Ref.Key(), r.State, priority, r.Created, r.Version, string(b))
	} else {
		var res sql.Result
		res, e = t.tx.ExecContext(t.ctx, t.bind("UPDATE runs SET state=?,version=?,snapshot=? WHERE id=? AND version=?"), r.State, r.Version, string(b), r.ID, r.Version-1)
		if e == nil {
			n, err := res.RowsAffected()
			if err != nil || n != 1 {
				return domain.ErrStale
			}
		}
	}
	if e != nil {
		return e
	}
	var seq int64
	if e = t.row("UPDATE controller_lock SET seq=seq+1 WHERE id=1 RETURNING seq").Scan(&seq); e != nil {
		return e
	}
	if e = t.exec("INSERT INTO state_events VALUES(?,?,?,?,?,?,?,?)", seq, r.ID, r.Version, node, r.Epoch, event, r.State, t.now); e != nil {
		return e
	}
	return t.exec("INSERT INTO outbox(op_key,seq,target,state) VALUES(?,?,?,?)", domain.Key(r.ID, r.Version), seq, outboxTarget(r, event), "pending")
}
