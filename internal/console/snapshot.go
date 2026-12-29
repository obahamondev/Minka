package console

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/store"
)

// A receipt is safe to separate from the private snapshot. It does not name
// tenants, people, tickets, credentials, projects or local directories.
type SnapshotReceipt struct {
	Schema  string `json:"schema"`
	Digest  string `json:"digest"`
	Version int    `json:"database_version"`
	Ledgers int    `json:"ledgers"`
	Runs    int    `json:"runs"`
}
type snapshotIndex struct {
	Version int               `json:"version"`
	Control string            `json:"control"`
	Ledgers map[string]string `json:"ledgers"`
}

const snapshotLimit = 1 << 20

func snapshotRoot(from string) (string, error) {
	root, err := filepath.Abs(from)
	if err != nil || from == "" || root == "/" || !private(root, true) {
		return "", domain.ErrDenied
	}
	real, e := filepath.EvalSymlinks(root)
	if e != nil || real != root {
		return "", domain.ErrDenied
	}
	return root, nil
}
func syncPath(path string) error {
	f, e := os.Open(path)
	if e != nil {
		return e
	}
	return errors.Join(f.Sync(), f.Close())
}
func stagePrivate(from, dest string, write func(string) error) error {
	out, e := filepath.Abs(dest)
	if dest == "" || e != nil || out == from || strings.HasPrefix(out, from+string(filepath.Separator)) {
		return domain.ErrDenied
	}
	parent, e := snapshotRoot(filepath.Dir(out))
	if e != nil {
		return e
	}
	if _, e = os.Lstat(out); !os.IsNotExist(e) {
		return domain.ErrConflict
	}
	tmp, e := os.MkdirTemp(parent, ".minka-control-")
	if e != nil {
		return e
	}
	temp := true
	defer func() {
		if temp {
			os.RemoveAll(tmp)
		}
	}()
	if e = write(tmp); e != nil {
		return e
	}
	if e = syncPath(tmp); e != nil {
		return e
	}
	if _, e = os.Lstat(out); !os.IsNotExist(e) {
		return domain.ErrConflict
	}
	if e = os.Rename(tmp, out); e != nil {
		return e
	}
	temp = false
	return syncPath(parent)
}
func controlBytes(from string, dst io.Writer) (string, error) {
	if !private(from, false) {
		return "", domain.ErrDenied
	}
	f, e := os.OpenFile(from, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if e != nil {
		return "", e
	}
	defer f.Close()
	h := sha256.New()
	if _, e = io.Copy(io.MultiWriter(dst, h), f); e != nil {
		return "", e
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}
func (idx snapshotIndex) receipt(raw []byte, runs int) SnapshotReceipt {
	return SnapshotReceipt{"minka.console.snapshot.v1", domain.Hash(raw), idx.Version, len(idx.Ledgers), runs}
}

// Snapshot requires all console processes to have released their shared lock.
// Grants, certificates, TLS keys, worker files and model profiles stay outside.
func Snapshot(ctx context.Context, source, dest string) (SnapshotReceipt, error) {
	root, e := snapshotRoot(source)
	if e != nil {
		return SnapshotReceipt{}, e
	}
	lock, e := lockRoot(root, true)
	if e != nil {
		return SnapshotReceipt{}, e
	}
	defer lock.Close()
	var result SnapshotReceipt
	e = stagePrivate(root, dest, func(tmp string) error {
		projects, e := copyControl(ctx, filepath.Join(root, "console.sqlite"), tmp)
		if e != nil {
			return e
		}
		entries, e := os.ReadDir(root)
		if e != nil {
			return e
		}
		for _, file := range entries {
			if id, ok := strings.CutPrefix(file.Name(), "runs-"); ok && (!file.IsDir() || projects[id] == nil) {
				return domain.ErrCorrupt
			}
		}
		idx := snapshotIndex{Version: consoleSchema, Ledgers: map[string]string{}}
		runs := 0
		for id, ids := range projects {
			name := "runs-" + id
			dir := filepath.Join(root, name)
			if _, err := os.Lstat(dir); os.IsNotExist(err) && len(ids) == 0 {
				continue
			}
			r, e := store.BackupClosedLedger(ctx, dir, filepath.Join(tmp, name), id, ids)
			if e != nil {
				return e
			}
			idx.Ledgers[id] = r.ID
			runs += r.Runs
		}
		db := filepath.Join(tmp, "console.sqlite")
		if err := syncPath(db); err != nil {
			return err
		}
		if idx.Control, e = controlBytes(db, io.Discard); e != nil {
			return e
		}
		raw, e := json.Marshal(idx)
		if e != nil || len(raw) > snapshotLimit {
			return domain.ErrInvalid
		}
		seal := filepath.Join(tmp, snapshotSeal)
		if e = os.WriteFile(seal, raw, 0600); e != nil {
			return e
		}
		if e = syncPath(seal); e != nil {
			return e
		}
		result = idx.receipt(raw, runs)
		return nil
	})
	if e != nil {
		return SnapshotReceipt{}, e
	}
	return result, nil
}

// Check the external digest before parsing an index or opening a database.
func readSnapshot(ctx context.Context, root, expected string) (snapshotIndex, SnapshotReceipt, error) {
	var idx snapshotIndex
	var zero SnapshotReceipt
	seal := filepath.Join(root, snapshotSeal)
	if !domain.Digest(expected) || !private(seal, false) {
		return idx, zero, domain.ErrDenied
	}
	f, e := os.OpenFile(seal, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if e != nil {
		return idx, zero, e
	}
	raw, e := io.ReadAll(io.LimitReader(f, snapshotLimit+1))
	f.Close()
	if e != nil || len(raw) > snapshotLimit || domain.Hash(raw) != expected || domain.Strict(raw, &idx) != nil || idx.Version != consoleSchema || idx.Ledgers == nil {
		return idx, zero, domain.ErrCorrupt
	}
	items, e := os.ReadDir(root)
	if e != nil || len(items) != len(idx.Ledgers)+2 {
		return idx, zero, domain.ErrCorrupt
	}
	db := filepath.Join(root, "console.sqlite")
	if got, e := controlBytes(db, io.Discard); e != nil || got != idx.Control {
		return idx, zero, domain.ErrCorrupt
	}
	if e = checkControl(ctx, db, true); e != nil {
		return idx, zero, e
	}
	runs := 0
	for id, digest := range idx.Ledgers {
		if len(id) != 26 || !slug.MatchString(id) || !domain.Digest(digest) {
			return idx, zero, domain.ErrCorrupt
		}
		dir := filepath.Join(root, "runs-"+id)
		if !private(dir, true) {
			return idx, zero, domain.ErrCorrupt
		}
		receipt, e := store.VerifyBackup(ctx, dir, digest)
		if e != nil {
			return idx, zero, e
		}
		runs += receipt.Runs
	}
	return idx, idx.receipt(raw, runs), nil
}
func VerifySnapshot(ctx context.Context, from, expected string) (SnapshotReceipt, error) {
	root, e := snapshotRoot(from)
	if e != nil {
		return SnapshotReceipt{}, e
	}
	_, result, e := readSnapshot(ctx, root, expected)
	return result, e
}
func RestoreSnapshot(ctx context.Context, from, expected, dest string) (SnapshotReceipt, error) {
	root, e := snapshotRoot(from)
	if e != nil {
		return SnapshotReceipt{}, e
	}
	idx, result, e := readSnapshot(ctx, root, expected)
	if e != nil {
		return SnapshotReceipt{}, e
	}
	e = stagePrivate(root, dest, func(tmp string) error {
		out := filepath.Join(tmp, "console.sqlite")
		f, e := os.OpenFile(out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			return e
		}
		got, e := controlBytes(filepath.Join(root, "console.sqlite"), f)
		if errors.Join(e, f.Sync(), f.Close()) != nil || got != idx.Control {
			return domain.ErrCorrupt
		}
		if e = checkControl(ctx, out, true); e != nil {
			return e
		}
		for id, digest := range idx.Ledgers {
			name := "runs-" + id
			if _, e = store.Restore(ctx, filepath.Join(root, name), filepath.Join(tmp, name), digest); e != nil {
				return e
			}
		}
		return nil
	})
	if e != nil {
		return SnapshotReceipt{}, e
	}
	return result, nil
}
