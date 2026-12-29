package store

import (
	"errors"
	"github.com/obahamondev/Minka/internal/domain"
	"os"
	"path/filepath"
	"testing"
)

func TestPortableSnapshot(t *testing.T) {
	ctx := t.Context()
	db := database(t)
	id := admit(t, db)
	l := claim(t, db, id)
	if e := db.exportView(ctx, filepath.Join(t.TempDir(), "busy.sqlite")); !errors.Is(e, domain.ErrBusy) {
		t.Fatal(e)
	}
	ok(t, db, l)
	path := filepath.Join(t.TempDir(), "ready.sqlite")
	if e := db.exportView(ctx, path); e != nil {
		t.Fatal(e)
	}
	restored, e := SQLite(ctx, path)
	if e != nil {
		t.Fatal(e)
	}
	defer restored.Close()
	if e = restored.Cancel(ctx, id); e != nil {
		t.Fatal(e)
	}
	src, e := db.Load(ctx, id)
	if e != nil || src.State != "queued" {
		t.Fatal(e)
	}
	after, e := restored.Events(ctx, id)
	if e != nil || len(after) != 4 || after[3].Seq != 4 {
		t.Fatal(e)
	}
}
func TestSnapshotStaysOutsideSource(t *testing.T) {
	dir := t.TempDir()
	live := filepath.Join(dir, "live")
	if e := os.MkdirAll(filepath.Join(live, "objects"), 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.Symlink(live, filepath.Join(dir, "alias")); e != nil {
		t.Fatal(e)
	}
	for _, rel := range []string{"live", "live/sub", "live/objects/new", "alias/new"} {
		if _, e := outside(live, filepath.Join(dir, rel)); !errors.Is(e, domain.ErrDenied) {
			t.Fatal(rel, e)
		}
	}
	if _, e := outside(live, filepath.Join(dir, "sibling")); e != nil {
		t.Fatal(e)
	}
}
