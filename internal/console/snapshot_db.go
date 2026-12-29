package console

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"syscall"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/store"
)

const (
	consoleApplicationID = 0x4d4b4350
	consoleSchema        = 7
	snapshotSeal         = "CONTROL-SNAPSHOT"
)

func lockRoot(root string, exclusive bool) (*os.File, error) {
	mode := syscall.LOCK_SH
	if exclusive {
		mode = syscall.LOCK_EX
	}
	f, e := os.OpenFile(root, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_DIRECTORY, 0)
	if e != nil {
		return nil, e
	}
	if syscall.Flock(int(f.Fd()), mode|syscall.LOCK_NB) != nil {
		f.Close()
		return nil, domain.ErrBusy
	}
	if _, e := os.Lstat(filepath.Join(root, snapshotSeal)); !os.IsNotExist(e) {
		f.Close()
		return nil, domain.ErrDenied
	}
	return f, nil
}

func frozenURI(file string) string {
	u := url.URL{Scheme: "file", Path: file, RawQuery: "mode=ro&immutable=1&_query_only=1"}
	return u.String()
}

func checkControl(ctx context.Context, src string, sealed bool) error {
	if !private(src, false) {
		return domain.ErrDenied
	}
	for _, suffix := range []string{"-journal", "-wal", "-shm"} {
		if _, e := os.Lstat(src + suffix); !os.IsNotExist(e) {
			return domain.ErrBusy
		}
	}
	db, e := sql.Open("sqlite3", frozenURI(src))
	if e != nil {
		return e
	}
	defer db.Close()
	var app, version, bad int
	var integrity string
	if db.QueryRowContext(ctx, "PRAGMA application_id").Scan(&app) != nil || app != consoleApplicationID ||
		db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version) != nil || version != consoleSchema ||
		db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&integrity) != nil || integrity != "ok" ||
		db.QueryRowContext(ctx, "SELECT COUNT(*) FROM pragma_foreign_key_check").Scan(&bad) != nil || bad != 0 {
		return domain.ErrCorrupt
	}
	if sealed {
		const active = `SELECT (SELECT count(*) FROM sessions)+(SELECT count(*) FROM identity_links)+
 (SELECT count(*) FROM challenges)+(SELECT count(*) FROM connections WHERE status!='rate_limited' OR receipt IS NOT NULL)`
		if db.QueryRowContext(ctx, active).Scan(&bad) != nil || bad != 0 {
			return domain.ErrCorrupt
		}
	}
	return nil
}

// Copy durable rows into a clean database, never through a raw source copy.
// This omits even free pages containing old sessions or PKCE verifiers.
// Permissions, identity links already confirmed, request keys, lost-ack
// reservations and throttles survive. A positive connection must be reprobed.
func copyControl(ctx context.Context, src, dest string) (map[string]map[string]store.ConsoleAdmission, error) {
	if err := checkControl(ctx, src, false); err != nil {
		return nil, err
	}
	staged, e := Open(ctx, dest)
	if e != nil {
		return nil, e
	}
	projects := map[string]map[string]store.ConsoleAdmission{}
	e = staged.write(ctx, func(tx *sql.Tx) error {
		if _, e := tx.ExecContext(ctx, "PRAGMA trusted_schema=OFF"); e != nil {
			return e
		}
		if _, e := tx.ExecContext(ctx, "ATTACH DATABASE ? AS old", frozenURI(src)); e != nil {
			return e
		}
		if _, e := tx.ExecContext(ctx, "PRAGMA defer_foreign_keys=ON"); e != nil {
			return e
		}
		// Schema drift must fail closed. Reject extra columns, tables,
		// application triggers or incompatible migrations in either direction.
		for _, pair := range [][2]string{{"main", "old"}, {"old", "main"}} {
			var diff int
			if e := tx.QueryRowContext(ctx, "SELECT count(*) FROM (SELECT name,sql FROM "+pair[0]+".sqlite_schema EXCEPT SELECT name,sql FROM "+pair[1]+".sqlite_schema)").Scan(&diff); e != nil || diff != 0 {
				return domain.ErrCorrupt
			}
		}
		tables := []string{"users", "identities", "audit", "workspaces", "members", "projects", "project_members", "choices", "plans", "previews", "tickets", "revisions", "admissions", "designs", "inbox", "events", "commands", "issue_deliveries", "tracker_polls", "tracker_items", "tracker_changes", "portable_imports", "policy_reviews", "policy_decisions", "catalog_imports", "catalog_stages"}
		var count int
		if e := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM main.sqlite_schema WHERE type='table' AND name NOT LIKE 'sqlite_%'").Scan(&count); e != nil || count != len(tables)+4 {
			return domain.ErrCorrupt
		}
		for _, table := range tables {
			if _, e := tx.ExecContext(ctx, "INSERT INTO main."+table+" SELECT * FROM old."+table); e != nil {
				return e
			}
		}
		if _, e := tx.ExecContext(ctx, "INSERT INTO main.connections SELECT * FROM old.connections WHERE status='rate_limited' AND receipt IS NULL"); e != nil {
			return e
		}
		rows, e := tx.QueryContext(ctx, `SELECT p.id,a.run_id,coalesce(a.ticket,''),coalesce(a.revision,0),coalesce(s.digest,'')
 FROM main.projects p
 LEFT JOIN main.admissions a ON p.id=a.project AND p.workspace=a.workspace
 LEFT JOIN main.tickets t ON t.id=a.ticket AND t.project=p.id AND t.workspace=p.workspace
 LEFT JOIN main.plans s ON s.version=t.version AND s.project=p.id AND s.workspace=p.workspace`)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var project string
			var run sql.NullString
			var item store.ConsoleAdmission
			if e = rows.Scan(&project, &run, &item.Ticket, &item.Revision, &item.Policy); e != nil {
				return e
			}
			if !slug.MatchString(project) || len(project) != 26 {
				return domain.ErrCorrupt
			}
			if projects[project] == nil {
				projects[project] = map[string]store.ConsoleAdmission{}
			}
			if run.Valid {
				if _, dup := projects[project][run.String]; !domain.Digest(run.String) || dup || !domain.Digest(item.Policy) || item.Revision < 1 || item.Ticket == "" {
					return domain.ErrCorrupt
				}
				projects[project][run.String] = item
			}
		}
		return rows.Err()
	})
	if e = errors.Join(e, staged.Close()); e != nil {
		return nil, e
	}
	return projects, checkControl(ctx, filepath.Join(dest, "console.sqlite"), true)
}
