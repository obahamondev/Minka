package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/domain"
)

// A backup receipt binds database bytes to the sorted object inventory.
// Keep its ID in a separate trusted place to detect wholesale replacement.
type BackupReceipt struct {
	Version, Runs, Files           int
	Database, Objects, Effects, ID string
}

func outside(from, dest string) (string, error) {
	if from == "" || dest == "" {
		return "", domain.ErrInvalid
	}
	src, e := filepath.Abs(from)
	if e != nil {
		return "", e
	}
	src, e = filepath.EvalSymlinks(src)
	if e != nil {
		return "", e
	}
	abs, e := filepath.Abs(dest)
	if e != nil {
		return "", e
	}
	parent, e := filepath.EvalSymlinks(filepath.Dir(abs))
	if e != nil {
		return "", e
	}
	resolved := filepath.Join(parent, filepath.Base(abs))
	if rel, e := filepath.Rel(src, resolved); e != nil || rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", domain.ErrDenied
	}
	return resolved, nil
}

// A portable export uses a single snapshot, so a changing outbox cannot be
// mixed with events from another database version. Never read TLS material.
func (s *DB) exportView(ctx context.Context, path string) error {
	tx, e := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if e != nil {
		return e
	}
	defer tx.Rollback()
	dst, e := SQLite(ctx, path)
	if e != nil {
		return e
	}
	if e = dst.importView(ctx, tx, ""); e != nil {
		dst.Close()
		return e
	}
	if e = dst.Close(); e != nil {
		return e
	}
	return tx.Commit()
}
func safeFile(path string) (*os.File, error) {
	f, e := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if e != nil {
		return nil, e
	}
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 || st.Sys().(*syscall.Stat_t).Nlink != 1 || st.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		f.Close()
		return nil, domain.ErrCorrupt
	}
	return f, nil
}
func smallFile(path string) ([]byte, error) {
	f, e := safeFile(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	data, e := io.ReadAll(io.LimitReader(f, 4097))
	if e != nil || len(data) > 4096 {
		return nil, domain.ErrCorrupt
	}
	return data, nil
}
func databaseBytes(path string, out io.Writer) (string, error) {
	f, e := safeFile(path)
	if e != nil {
		return "", e
	}
	defer f.Close()
	h := sha256.New()
	if _, e = io.Copy(io.MultiWriter(h, out), f); e != nil {
		return "", e
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}

func archive(ctx context.Context, dir string) (BackupReceipt, error) {
	var b BackupReceipt
	b.Version = 1
	abs, e := filepath.Abs(dir)
	if e != nil {
		return b, e
	}
	for _, p := range []string{abs, filepath.Join(abs, "objects")} {
		if info, e := os.Lstat(p); e != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
			return b, domain.ErrCorrupt
		}
	}
	path := filepath.Join(abs, "state.sqlite")
	b.Database, e = databaseBytes(path, io.Discard)
	if e != nil {
		return b, e
	}
	entries, e := os.ReadDir(abs)
	if e != nil {
		return b, e
	}
	effects := map[string]string{}
	for _, entry := range entries {
		name := entry.Name()
		if name == "state.sqlite" || name == "objects" || name == "COMPLETE" {
			continue
		}
		if !strings.HasPrefix(name, "effect-") || !domain.Digest("sha256:"+strings.TrimPrefix(name, "effect-")) {
			return b, domain.ErrCorrupt
		}
		value, e := smallFile(filepath.Join(abs, name))
		if e != nil || !domain.Digest(string(value)) {
			return b, domain.ErrCorrupt
		}
		effects[name] = string(value)
	}
	b.Effects = domain.Key(effects)
	obj, e := artifacts.Open(filepath.Join(abs, "objects"))
	if e != nil {
		return b, e
	}
	defer obj.Close()
	entries, e = os.ReadDir(filepath.Join(abs, "objects"))
	if e != nil {
		return b, e
	}
	keys := []string{}
	for _, f := range entries {
		key := "sha256:" + f.Name()
		if _, e = obj.Get(ctx, key); e != nil {
			return b, domain.ErrCorrupt
		}
		keys = append(keys, key)
	}
	for _, digest := range effects {
		if _, e = obj.Get(ctx, digest); e != nil {
			return b, domain.ErrCorrupt
		}
	}
	b.Objects = domain.Key(keys)
	b.Files = len(keys)
	u := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro&immutable=1&_query_only=1"}
	db, e := sql.Open("sqlite3", u.String())
	if e != nil {
		return b, e
	}
	defer db.Close()
	var check string
	var bad int
	if db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&check) != nil || check != "ok" || db.QueryRowContext(ctx, "SELECT COUNT(*) FROM pragma_foreign_key_check").Scan(&bad) != nil || bad != 0 {
		return b, domain.ErrCorrupt
	}
	s := &DB{db: db}
	ids, e := s.List(ctx)
	if e != nil {
		return b, e
	}
	for _, id := range ids {
		if _, e = s.Audit(ctx, id, obj); e != nil {
			return b, e
		}
	}
	b.Runs = len(ids)
	b.ID = domain.Key(b)
	return b, nil
}
func syncDir(path string) error {
	f, e := os.Open(path)
	if e != nil {
		return e
	}
	defer f.Close()
	return f.Sync()
}

func sealBackup(ctx context.Context, dir string) error {
	b, e := archive(ctx, dir)
	if e != nil {
		return e
	}
	raw, e := json.Marshal(b)
	if e != nil {
		return e
	}
	f, e := os.OpenFile(filepath.Join(dir, "COMPLETE"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	if _, e = f.Write(append(raw, '\n')); e == nil {
		e = f.Sync()
	}
	closeErr := f.Close()
	if e != nil {
		return e
	}
	if closeErr != nil {
		return closeErr
	}
	return syncDir(dir)
}
func VerifyBackup(ctx context.Context, dir, expected string) (BackupReceipt, error) {
	var b BackupReceipt
	raw, e := smallFile(filepath.Join(dir, "COMPLETE"))
	if e != nil || domain.Strict(raw, &b) != nil || b.Version != 1 || !domain.Digest(b.ID) || expected != "" && b.ID != expected {
		return BackupReceipt{}, domain.ErrCorrupt
	}
	actual, e := archive(ctx, dir)
	if e != nil || actual != b {
		return BackupReceipt{}, domain.ErrCorrupt
	}
	return b, nil
}

// Restore never opens the original database for writing. Recheck the
// copy before promoting it from a private staging directory.
func Restore(ctx context.Context, from, dest, expected string) (BackupReceipt, error) {
	var empty BackupReceipt
	if dest == "" || !domain.Digest(expected) {
		return empty, domain.ErrInvalid
	}
	abs, e := outside(from, dest)
	if e != nil {
		return empty, e
	}
	if _, e = os.Lstat(abs); !os.IsNotExist(e) {
		return empty, domain.ErrConflict
	}
	b, e := VerifyBackup(ctx, from, expected)
	if e != nil {
		return empty, e
	}
	parent := filepath.Dir(abs)
	tmp, e := os.MkdirTemp(parent, ".minka-restore-")
	if e != nil {
		return empty, e
	}
	defer os.RemoveAll(tmp)
	f, e := os.OpenFile(filepath.Join(tmp, "state.sqlite"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return empty, e
	}
	digest, e := databaseBytes(filepath.Join(from, "state.sqlite"), f)
	if e == nil {
		e = f.Sync()
	}
	closeErr := f.Close()
	if e != nil || closeErr != nil || digest != b.Database {
		return empty, domain.ErrCorrupt
	}
	if e = copyObjects(ctx, from, tmp); e != nil {
		return empty, e
	}
	copyProof, e := archive(ctx, tmp)
	if e != nil || copyProof != b {
		return empty, domain.ErrCorrupt
	}
	if e = syncDir(tmp); e != nil {
		return empty, e
	}
	if e = os.Rename(tmp, abs); e != nil {
		return empty, e
	}
	return b, syncDir(parent)
}

func copyObjects(ctx context.Context, srcDir, dstDir string) error {
	src, e := artifacts.Open(filepath.Join(srcDir, "objects"))
	if e != nil {
		return e
	}
	defer src.Close()
	dst, e := artifacts.Open(filepath.Join(dstDir, "objects"))
	if e != nil {
		return e
	}
	defer dst.Close()
	list, e := os.ReadDir(filepath.Join(srcDir, "objects"))
	if e != nil {
		return e
	}
	for _, entry := range list {
		if strings.HasPrefix(entry.Name(), ".tmp-") {
			continue
		}
		key := "sha256:" + entry.Name()
		data, e := src.Get(ctx, key)
		if e != nil {
			return e
		}
		if out, e := dst.Put(ctx, data); e != nil || out != key {
			return domain.ErrCorrupt
		}
	}
	// Local lost-ack receipts are an explicit part of recovery. Never copy
	// arbitrary worker directories, environment files or live SQLite journals.
	entries, e := os.ReadDir(srcDir)
	if e != nil {
		return e
	}
	for _, f := range entries {
		name := f.Name()
		if !strings.HasPrefix(name, "effect-") {
			continue
		}
		if !domain.Digest("sha256:" + strings.TrimPrefix(name, "effect-")) {
			return domain.ErrCorrupt
		}
		data, e := smallFile(filepath.Join(srcDir, name))
		if e != nil || !domain.Digest(string(data)) {
			return domain.ErrCorrupt
		}
		if e = os.WriteFile(filepath.Join(dstDir, name), data, 0600); e != nil {
			return e
		}
	}
	return nil
}
