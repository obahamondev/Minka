//go:build linux

package workspace

import (
	"github.com/obahamondev/Minka/internal/agent"
	"github.com/obahamondev/Minka/internal/domain"
	"os"
	"path/filepath"
	"testing"
)

func TestIsolation(t *testing.T) {
	scope := agent.Scope{Run: domain.Key("run"), Role: "implement", Input: domain.Key("i"), Epoch: 1, Workspace: "w", Account: "a", Model: "stub", Effort: "low", Policy: domain.Key("p")}
	parent := filepath.Join(t.TempDir(), "work")
	if e := os.Mkdir(parent, 0700); e != nil {
		t.Fatal(e)
	}
	files := map[string][]byte{"src/x.go": []byte("package x")}
	allowed := []string{"src/x.go"}
	a, e := Prepare(parent, scope, files, allowed)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = Prepare(parent, scope, files, allowed); e == nil {
		t.Fatal("duplicate workspace")
	}
	if _, e = (Launcher{Checkout: a}).Open(t.Context(), scope); e == nil {
		t.Fatal("unapproved launcher")
	}
	scope.Run = domain.Key("other")
	b, e := Prepare(parent, scope, files, allowed)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(a.dir, "src/x.go"), []byte("package y"), 0600); e != nil {
		t.Fatal(e)
	}
	if changes, e := b.Changes(allowed); e != nil || len(changes) > 0 {
		t.Fatal("cross-workspace change", e)
	}
	if e = os.Symlink(filepath.Join(b.dir, "src/x.go"), filepath.Join(a.dir, "src/z.go")); e != nil {
		t.Fatal(e)
	}
	if e = os.Mkdir(filepath.Join(b.dir, ".codex"), 0700); e != nil {
		t.Fatal(e)
	}
	if _, e = b.Changes(allowed); e == nil {
		t.Fatal("foreign configuration directory accepted")
	}
	if _, e = a.Changes(allowed); e == nil {
		t.Fatal("symlink accepted")
	}
}
