//go:build linux

package main

import (
	"encoding/json"
	"errors"
	"github.com/obahamondev/Minka/internal/worker"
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

func TestReviewDigestBeforeAdmission(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "operator")
	state := filepath.Join(root, "state")
	profile := worker.Profile{Project: "pilot", Socket: filepath.Join(root, "run", "authority.sock"), WorkDir: filepath.Join(root, "work"), CheckerRoot: filepath.Join(root, "rootfs"), Model: "example", Effort: "medium", Account: "alias", WorkerDigest: domain.Key("worker"), CheckerDigest: domain.Key("checker"), Toolchain: "go1.26.12"}
	raw, e := json.Marshal(profile)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(file, raw, 0600); e != nil {
		t.Fatal(e)
	}
	if e = run(t.Context(), []string{"codex", "run", "-worker", file, "-ticket", "../../testdata/model-pilot.json", "-state", state, "-request", domain.Key("old")}); !errors.Is(e, domain.ErrStale) {
		t.Fatal("request should fail before contacting supervisor", e)
	}
	if _, e = os.Stat(state); !os.IsNotExist(e) {
		t.Fatal("created state for stale request")
	}
}
