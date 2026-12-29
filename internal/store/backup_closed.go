package store

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/obahamondev/Minka/internal/domain"
)

// ConsoleAdmission pins the ticket revision and configuration that created a run.
type ConsoleAdmission struct {
	Ticket   string
	Revision int64
	Policy   string
}

// BackupClosedLedger is for a quiescent console holding its exclusive directory
// lock. Never create objects, recover a WAL or migrate a source just to copy it.
func BackupClosedLedger(ctx context.Context, source, destination, project string, expected map[string]ConsoleAdmission) (BackupReceipt, error) {
	var empty BackupReceipt
	dst, e := outside(source, destination)
	if e != nil || !domain.ID(project) {
		return empty, domain.ErrInvalid
	}
	src, e := filepath.Abs(source)
	if e != nil {
		return empty, e
	}
	real, e := filepath.EvalSymlinks(src)
	if e != nil || real != src {
		return empty, domain.ErrDenied
	}
	info, e := os.Lstat(src)
	if e != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return empty, domain.ErrDenied
	}
	old := filepath.Join(src, "state.sqlite")
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if _, e := os.Lstat(old + suffix); !os.IsNotExist(e) {
			return empty, domain.ErrBusy
		}
	}
	if _, e := os.Lstat(filepath.Join(src, "COMPLETE")); !os.IsNotExist(e) {
		return empty, domain.ErrDenied
	}
	if e = os.Mkdir(dst, 0700); e != nil {
		return empty, e
	}
	target := filepath.Join(dst, "state.sqlite")
	f, e := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return empty, e
	}
	_, e = databaseBytes(old, f)
	if e == nil {
		e = f.Sync()
	}
	closeErr := f.Close()
	if e != nil || closeErr != nil {
		return empty, domain.ErrCorrupt
	}

	// Admission can exist before the first artifact. Do not implicitly
	// initialize a missing source directory, or drop orphan effect receipts.
	objects := filepath.Join(src, "objects")
	if i, e := os.Lstat(objects); os.IsNotExist(e) {
		entries, err := os.ReadDir(src)
		if err != nil {
			return empty, err
		}
		for _, v := range entries {
			if strings.HasPrefix(v.Name(), "effect-") {
				return empty, domain.ErrCorrupt
			}
		}
		if e = os.Mkdir(filepath.Join(dst, "objects"), 0700); e != nil {
			return empty, e
		}
	} else if e != nil || !i.IsDir() || i.Mode().Perm()&0077 != 0 || i.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return empty, domain.ErrDenied
	} else if e = copyObjects(ctx, src, dst); e != nil {
		return empty, e
	}

	u := url.URL{Scheme: "file", Path: target, RawQuery: "mode=ro&immutable=1&_query_only=1"}
	db, e := sql.Open("sqlite3", u.String())
	if e != nil {
		return empty, e
	}
	defer db.Close()
	s := &DB{db: db}
	var version int
	if db.QueryRowContext(ctx, "SELECT MAX(version) FROM schema_version").Scan(&version) != nil || version != 5 {
		return empty, domain.ErrCorrupt
	}
	ids, e := s.List(ctx)
	if e != nil || len(ids) != len(expected) {
		return empty, domain.ErrStale
	}
	for _, id := range ids {
		r, e := s.Load(ctx, id)
		admission, ok := expected[id]
		if e != nil || !ok || r.Profile.Project != project || r.Profile.Target != "inbox" || r.Profile.Version != "console-v1" || r.Workflow.Mode != "preview" ||
			r.Profile.Policy != admission.Policy || r.Item.Project != project || r.Item.Native != admission.Ticket ||
			r.Item.Revision != "r"+strconv.FormatInt(admission.Revision, 10) {
			return empty, domain.ErrStale
		}
	}
	if e = sealBackup(ctx, dst); e != nil {
		return empty, e
	}
	return VerifyBackup(ctx, dst, "")
}
