package store

import (
	"errors"
	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/domain"
	"os"
	"path/filepath"
	"testing"
)

func TestRestoreReceiptAndEffect(t *testing.T) {
	ctx := t.Context()
	base := t.TempDir()
	live := filepath.Join(base, "live")
	snapshot := filepath.Join(base, "archive")
	dest := filepath.Join(base, "restored")
	db, e := SQLite(ctx, filepath.Join(live, "state.sqlite"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	objects, e := artifacts.Open(filepath.Join(live, "objects"))
	if e != nil {
		t.Fatal(e)
	}
	defer objects.Close()
	id := admit(t, db)
	l := claim(t, db, id)
	manifest := artifacts.Manifest{Run: id, Node: l.Node.ID, Epoch: l.Epoch, Input: l.Input, Schema: l.Node.Emits}
	digest, e := artifacts.Save(ctx, objects, manifest, artifacts.Bundle{"item.json": []byte("{}")})
	if e != nil {
		t.Fatal(e)
	}
	if e = db.Complete(ctx, l, Outcome{Manifest: digest, Action: "ok"}); e != nil {
		t.Fatal(e)
	}
	receipt, e := objects.Put(ctx, []byte("evidence"))
	if e != nil {
		t.Fatal(e)
	}
	name := "effect-" + domain.Key("op")[7:]
	if e = os.WriteFile(filepath.Join(live, name), []byte(receipt), 0600); e != nil {
		t.Fatal(e)
	}
	if e = db.BackupLocal(ctx, live, snapshot); e != nil {
		t.Fatal(e)
	}
	b, e := VerifyBackup(ctx, snapshot, "")
	if e != nil || b.Runs != 1 || b.Files != 3 {
		t.Fatal(b, e)
	}
	if _, e = Restore(ctx, snapshot, dest, domain.Key("other")); !errors.Is(e, domain.ErrCorrupt) {
		t.Fatal("untrusted digest", e)
	}
	if _, e = Restore(ctx, snapshot, dest, b.ID); e != nil {
		t.Fatal(e)
	}
	if value, e := os.ReadFile(filepath.Join(dest, name)); e != nil || string(value) != receipt {
		t.Fatal("effect missing", e)
	}
	if _, e = Restore(ctx, snapshot, dest, b.ID); !errors.Is(e, domain.ErrConflict) {
		t.Fatal("overwrote state", e)
	}
	if _, e = db.db.Exec("DELETE FROM outbox WHERE seq=(SELECT MAX(seq) FROM outbox)"); e != nil {
		t.Fatal(e)
	}
	if _, e = db.Audit(ctx, id, objects); !errors.Is(e, domain.ErrCorrupt) {
		t.Fatal("missing outbox ignored", e)
	}
	if e = os.WriteFile(filepath.Join(snapshot, name), []byte(domain.Key("tampered")), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = VerifyBackup(ctx, snapshot, b.ID); !errors.Is(e, domain.ErrCorrupt) {
		t.Fatal("changed effect ignored", e)
	}
}
