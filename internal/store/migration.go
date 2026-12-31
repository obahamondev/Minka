package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/obahamondev/Minka/internal/domain"
)

// Only an operator-supplied, password-free TLS client profile may activate a
// migrated directory. Never store a connection string in the state directory.
func connectionProfile(path string) (string, string, error) {
	raw, e := smallFile(path)
	if e != nil {
		return "", "", domain.ErrDenied
	}
	dsn := strings.TrimSpace(string(raw))
	u, e := url.Parse(dsn)
	if e != nil || !validPostgres(u) || u.User == nil || u.User.Username() == "" || !regexp.MustCompile("^/[A-Za-z0-9_-]+$").MatchString(u.Path) {
		return "", "", domain.ErrDenied
	}
	if _, has := u.User.Password(); has {
		return "", "", domain.ErrDenied
	}
	for _, param := range []string{"sslcert", "sslkey", "sslrootcert"} {
		file := u.Query().Get(param)
		if !filepath.IsAbs(file) || filepath.Clean(file) != file {
			return "", "", domain.ErrDenied
		}
		st, e := os.Lstat(file)
		if e != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0022 != 0 || param == "sslkey" && st.Mode().Perm()&0077 != 0 {
			return "", "", domain.ErrDenied
		}
	}
	// Bind the database identity, allowing independent certificate rotation.
	return dsn, domain.Key("minka.postgres.v1", u.Host, u.Path, u.User.Username()), nil
}

func validPostgres(u *url.URL) bool {
	if u == nil || u.Scheme != "postgres" && u.Scheme != "postgresql" || u.Hostname() == "" || u.Fragment != "" || strings.ContainsAny(u.Host, ", \t\n") {
		return false
	}
	values, e := url.ParseQuery(u.RawQuery)
	if e != nil || values.Get("sslmode") != "verify-full" {
		return false
	}
	for k, v := range values {
		if len(v) != 1 || v[0] == "" {
			return false
		}
		switch k {
		case "sslmode", "sslrootcert", "sslcert", "sslkey", "connect_timeout", "application_name":
		default:
			return false
		}
	}
	return true
}

// Import metadata is written in the same transaction as the data. Reopening
// a partially prepared directory requires proof of a committed import.
type ImportReceipt struct {
	Origin, Database, Instance string
	Runs                       int
}

func OpenMigrated(ctx context.Context, dir, profile string) (*DB, error) {
	raw, e := smallFile(filepath.Join(dir, "POSTGRES"))
	var record ImportReceipt
	if e != nil || domain.Strict(raw, &record) != nil || !domain.Digest(record.Origin) || !domain.Digest(record.Instance) {
		return nil, domain.ErrDenied
	}
	dsn, key, e := connectionProfile(profile)
	if e != nil || key != record.Database {
		return nil, domain.ErrDenied
	}
	db, e := Postgres(ctx, dsn)
	if e != nil {
		return nil, domain.ErrDenied
	}
	var origin string
	if e = db.db.QueryRowContext(ctx, "SELECT origin FROM snapshot_import WHERE id=1").Scan(&origin); e != nil || origin != domain.Key(record.Origin, record.Instance) {
		db.Close()
		return nil, domain.ErrCorrupt
	}
	return db, nil
}

// A fixed column list prevents a source database from controlling SQL.
// The table order is the foreign-key order shared by the two drivers.
var transferTables = []struct{ name, columns string }{
	{"work_items", "item_id,binding,native,project,revision,updated_ns,payload_hash,current_run"},
	{"event_inbox", "source,delivery,payload_hash,received,run_id"},
	{"runs", "id,item_id,state,priority,created,version,snapshot"},
	{"state_events", "seq,run_id,version,node,epoch,event,state,occurred"},
	{"outbox", "op_key,seq,target,state,receipt"},
	{"attempts", "run_id,epoch,node,input_hash,started,state,manifest"},
	{"grants", "subject,run_id,node,actor,decision,issued,expires"},
	{"operations", "op_key,run_id,node,intent,state,receipt"},
	{"revocations", "policy_hash,revoked"},
	{"cost_holds", "op_key,run_id,reserved,settled,receipt"},
	{"sessions", "run_id,epoch,provider,thread_id,data"},
	{"tracker_bindings", "binding,policy_hash,cursor_value,epoch,expires,retry_at"},
}

type snapshotReader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (t *transaction) copyTable(src snapshotReader, table, cols string) error {
	rows, e := src.QueryContext(t.ctx, "SELECT "+cols+" FROM "+table)
	if e != nil {
		return e
	}
	defer rows.Close()
	fields := strings.Split(cols, ",")
	values, ptrs := make([]any, len(fields)), make([]any, len(fields))
	for i := range values {
		ptrs[i] = &values[i]
	}
	statement := "INSERT INTO " + table + "(" + cols + ") VALUES(?" + strings.Repeat(",?", len(fields)-1) + ")"
	stmt, e := t.tx.PrepareContext(t.ctx, t.bind(statement))
	if e != nil {
		return e
	}
	defer stmt.Close()
	for rows.Next() {
		if e = rows.Scan(ptrs...); e != nil {
			return e
		}
		if _, e = stmt.ExecContext(t.ctx, values...); e != nil {
			return e
		}
	}
	return rows.Err()
}
func (db *DB) importSnapshot(ctx context.Context, src *DB, origin string) error {
	if src == nil || src.pg || db == src || !domain.Digest(origin) {
		return domain.ErrDenied
	}
	return db.importView(ctx, src.db, origin)
}

// importView reads from one immutable database or a repeatable-read snapshot.
// The converted state retains operation keys, grants, holds and the global
// event sequence. A worker slot or outstanding poll forbids a cutover.
func (db *DB) importView(ctx context.Context, src snapshotReader, origin string) error {
	var seq, high, active int64
	if e := src.QueryRowContext(ctx, `SELECT seq,(SELECT COALESCE(MAX(seq),0) FROM state_events),
 (SELECT COUNT(*) FROM slots)+(SELECT COUNT(*) FROM tracker_bindings WHERE expires<>0)
 FROM controller_lock WHERE id=1`).Scan(&seq, &high, &active); e != nil || seq != high {
		return domain.ErrCorrupt
	}
	if active > 0 {
		return domain.ErrBusy
	}
	return db.write(ctx, func(t *transaction) error {
		var current int64
		if e := t.row("SELECT seq FROM controller_lock WHERE id=1").Scan(&current); e != nil || current != 0 {
			return domain.ErrConflict
		}
		targets := []string{"slots", "snapshot_import"}
		for _, table := range transferTables {
			targets = append(targets, table.name)
		}
		for _, name := range targets {
			var rows int
			if e := t.row("SELECT COUNT(*) FROM " + name).Scan(&rows); e != nil || rows != 0 {
				return domain.ErrConflict
			}
		}
		for _, table := range transferTables {
			if e := t.copyTable(src, table.name, table.columns); e != nil {
				return fmt.Errorf("copy %s: %w", table.name, domain.ErrCorrupt)
			}
		}
		if e := t.exec("UPDATE controller_lock SET seq=? WHERE id=1", seq); e != nil {
			return e
		}
		if origin == "" {
			return nil
		}
		return t.exec("INSERT INTO snapshot_import(id,origin) VALUES(1,?)", origin)
	})
}

// MigratePostgres operates only on a verified, quiescent local backup and
// a dedicated empty target. Objects remain local to a single controller.
func MigratePostgres(ctx context.Context, from, dest, expected, profile string) (ImportReceipt, error) {
	var empty ImportReceipt
	if dest == "" || !domain.Digest(expected) || profile == "" {
		return empty, domain.ErrInvalid
	}
	abs, e := outside(from, dest)
	if e != nil {
		return empty, e
	}
	if _, e = os.Lstat(abs); !os.IsNotExist(e) {
		return empty, domain.ErrConflict
	}
	dsn, key, e := connectionProfile(profile)
	if e != nil {
		return empty, e
	}
	staging, e := os.MkdirTemp(filepath.Dir(abs), ".minka-verified-")
	if e != nil {
		return empty, e
	}
	defer os.RemoveAll(staging)
	copyDir := filepath.Join(staging, "source")
	b, e := Restore(ctx, from, copyDir, expected)
	if e != nil {
		return empty, e
	}
	src, e := SQLite(ctx, filepath.Join(copyDir, "state.sqlite"))
	if e != nil {
		return empty, e
	}
	defer src.Close()
	record := ImportReceipt{Origin: b.ID, Database: key, Instance: domain.Key(rand.Text()), Runs: b.Runs}
	ready := filepath.Join(staging, "target")
	if e = os.Mkdir(ready, 0700); e != nil {
		return empty, e
	}
	if e = copyObjects(ctx, copyDir, ready); e != nil {
		return empty, e
	}
	data, e := json.Marshal(record)
	if e != nil {
		return empty, e
	}
	if e = os.WriteFile(filepath.Join(ready, "POSTGRES"), data, 0600); e != nil {
		return empty, e
	}
	target, e := Postgres(ctx, dsn)
	if e != nil {
		return empty, domain.ErrDenied
	}
	defer target.Close()
	// Install the guarded directory before COMMIT. OpenMigrated requires the
	// matching database row, including after a lost commit acknowledgement.
	if e = os.Rename(ready, abs); e != nil {
		return empty, e
	}
	if e = syncDir(filepath.Dir(abs)); e != nil {
		return empty, e
	}
	if e = target.importSnapshot(ctx, src, domain.Key(record.Origin, record.Instance)); e != nil {
		return empty, e
	}
	return record, nil
}
