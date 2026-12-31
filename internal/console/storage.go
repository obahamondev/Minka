// Package console implements authenticated control-plane operations. It never
// executes agent commands, imports a browser login or opens a user's CLI home.
package console

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"syscall"
	"time"

	_ "github.com/mattn/go-sqlite3"
	"github.com/obahamondev/Minka/internal/domain"
)

//go:embed schema.sql
var schema string

//go:embed connections.sql
var connectionSchema string

type Store struct {
	reader *sessionReader
	db     *sql.DB
	root   string
	lock   *os.File
	now    func() time.Time
}

func Open(ctx context.Context, dir string) (*Store, error) {
	root, err := filepath.Abs(dir)
	if err != nil || dir == "" || root == "/" {
		return nil, domain.ErrInvalid
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	actual, err := filepath.EvalSymlinks(root)
	if err != nil || actual != root || !private(root, true) {
		return nil, domain.ErrDenied
	}
	lock, e := lockRoot(root, false)
	if e != nil {
		return nil, e
	}
	ok := false
	defer func() {
		if !ok {
			lock.Close()
		}
	}()
	path := filepath.Join(root, "console.sqlite")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0600)
	if err != nil {
		return nil, err
	}
	f.Close()
	if !private(path, false) {
		return nil, domain.ErrDenied
	}
	u := url.URL{Scheme: "file", Path: path, RawQuery: "_foreign_keys=on&_busy_timeout=5000&_synchronous=FULL&_txlock=immediate"}
	db, err := sql.Open("sqlite3", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db, root: root, lock: lock, now: time.Now}
	if err = s.migrate(ctx); err != nil {
		db.Close()
		return nil, err
	}
	ok = true
	return s, nil
}

func private(path string, dir bool) bool {
	info, e := os.Lstat(path)
	if e != nil || info.Mode().Perm()&0077 != 0 || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return false
	}
	if dir {
		return info.IsDir()
	}
	return info.Mode().IsRegular() && info.Sys().(*syscall.Stat_t).Nlink == 1
}
func (s *Store) Close() error { return errors.Join(s.db.Close(), s.lock.Close()) }

func (s *Store) migrate(ctx context.Context) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		var version, app, count int
		for q, v := range map[string]*int{"PRAGMA application_id": &app, "PRAGMA user_version": &version, "SELECT COUNT(*) FROM sqlite_schema WHERE type='table'": &count} {
			if err := tx.QueryRowContext(ctx, q).Scan(v); err != nil {
				return err
			}
		}
		switch {
		case app == 0 && version == 0 && count == 0:
			if _, e := tx.ExecContext(ctx, schema); e != nil {
				return e
			}
			if _, e := tx.ExecContext(ctx, "PRAGMA application_id=0x4d4b4350"); e != nil {
				return e
			}
			version = 1
		case app == consoleApplicationID && version >= 1 && version <= consoleSchema:
			var v int
			if e := tx.QueryRowContext(ctx, "SELECT count(*) FROM users").Scan(&v); e != nil {
				return e
			}
		default:
			return errors.New("unknown control-plane database or newer schema")
		}
		if version == 1 {
			if _, e := tx.ExecContext(ctx, connectionSchema); e != nil {
				return e
			}
			version = 2
		}
		if version == 2 {
			for _, migration := range []string{trackerSchema, portableSchema} {
				if _, e := tx.ExecContext(ctx, migration); e != nil {
					return e
				}
			}
			version = 3
		}
		if version == 3 {
			if _, e := tx.ExecContext(ctx, identityLinksSchema); e != nil {
				return e
			}
			version = 4
		}
		if version == 4 {
			if _, e := tx.ExecContext(ctx, catalogSchema); e != nil {
				return e
			}
			version = 5
		}
		if version == 5 {
			if _, e := tx.ExecContext(ctx, policySchema); e != nil {
				return e
			}
			version = 6
		}
		if version == 6 {
			if _, e := tx.ExecContext(ctx, catalogStagesSchema); e != nil {
				return e
			}
			if _, e := tx.ExecContext(ctx, "PRAGMA user_version=7"); e != nil {
				return e
			}
		}
		var countTables int
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM sqlite_schema WHERE type='table' AND name IN ('connections','issue_deliveries','tracker_polls','tracker_items','tracker_changes','portable_imports','identity_links','catalog_imports','policy_reviews','policy_decisions','catalog_stages')").Scan(&countTables); err != nil || countTables != 11 {
			return domain.ErrCorrupt
		}
		return nil
	})
}
func (s *Store) write(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}
func audit(tx *sql.Tx, actor, action, scope, subject string, now int64) error {
	_, err := tx.Exec("INSERT INTO audit(actor,action,scope,subject,occurred) VALUES(?,?,?,?,?)", actor, action, scope, subject, now)
	return err
}
