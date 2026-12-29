package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/obahamondev/Minka/internal/domain"
)

func TestNoLiveFallback(t *testing.T) {
	dir := t.TempDir()
	private := filepath.Join(dir, "profile")
	state := filepath.Join(dir, "state")
	if e := os.WriteFile(private, []byte(`{"Project":"demo","Model":"example"}`), 0600); e != nil {
		t.Fatal(e)
	}
	if e := run(t.Context(), []string{"codex", "run", "-worker", private, "-ticket", "missing.json", "-state", state}); !errors.Is(e, domain.ErrDenied) {
		t.Fatal(e)
	}
	if _, e := os.Stat(state); !os.IsNotExist(e) {
		t.Fatal("state allocated before operator authorization")
	}
	if e := os.Symlink(private, filepath.Join(dir, "ticket")); e != nil {
		t.Fatal(e)
	}
	if _, e := readTicket(filepath.Join(dir, "ticket")); e == nil {
		t.Fatal("spool symlink accepted")
	}
}
