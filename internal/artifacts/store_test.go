package artifacts

import (
	"github.com/obahamondev/Minka/internal/domain"
	"os"
	"path/filepath"
	"testing"
)

func TestImmutable(t *testing.T) {
	d := filepath.Join(t.TempDir(), "objects")
	s, e := Open(d)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	ctx := t.Context()
	b := Bundle{"spec.md": []byte("approved")}
	m := Manifest{"plan.v1", domain.Key("run"), "spec", domain.Key("input"), 1, nil}
	key, e := Save(ctx, s, m, b)
	if e != nil {
		t.Fatal(e)
	}
	if dup, e := Save(ctx, s, m, b); e != nil || dup != key {
		t.Fatal(e)
	}
	if _, e = Read(ctx, s, key, m); e != nil {
		t.Fatal(e)
	}
	m.Epoch++
	if _, e = Read(ctx, s, key, m); e == nil {
		t.Fatal("accepted another epoch")
	}
	m.Epoch--
	name := filepath.Join(d, domain.Hash(b["spec.md"])[7:])
	if e = os.Chmod(name, 0600); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(name, []byte("modified"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = Read(ctx, s, key, m); e == nil {
		t.Fatal("tampering")
	}
	if e = os.Remove(name); e != nil {
		t.Fatal(e)
	}
	if e = os.Symlink(key[7:], name); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Put(ctx, b["spec.md"]); e == nil {
		t.Fatal("symlink accepted")
	}
	if _, e = s.Get(ctx, "../bad"); e == nil {
		t.Fatal("traversal")
	}
}
