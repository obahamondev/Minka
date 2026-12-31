package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"syscall"
	"unicode"
	"unicode/utf8"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/store"
)

// Explicit overrides are bounded regular files. Defaults come from the binary.
func inputFile(path string, fallback func() []byte) ([]byte, error) {
	if path == "" {
		if fallback == nil {
			return nil, domain.ErrInvalid
		}
		return fallback(), nil
	}
	f, e := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil || !info.Mode().IsRegular() || info.Size() > 256<<10 {
		return nil, domain.ErrInvalid
	}
	raw, e := io.ReadAll(io.LimitReader(f, 256<<10+1))
	if e != nil || len(raw) > 256<<10 {
		return nil, domain.ErrInvalid
	}
	return raw, nil
}
func version() error {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return domain.ErrInvalid
	}
	result := map[string]any{"version": info.Main.Version, "go": runtime.Version(), "os": runtime.GOOS, "arch": runtime.GOARCH}
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			result["commit"] = s.Value
		case "vcs.modified":
			result["modified"] = s.Value == "true"
		}
	}
	return printJSON(result)
}
func openState(ctx context.Context, dir string, create bool, profile string) (*store.DB, error) {
	if dir == "" {
		return nil, domain.ErrInvalid
	}
	if create && profile == "" {
		if e := os.MkdirAll(dir, 0700); e != nil {
			return nil, e
		}
	}
	info, e := os.Lstat(dir)
	if e != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return nil, fmt.Errorf("expected an existing private state directory: %w", domain.ErrDenied)
	}
	if _, e = os.Lstat(filepath.Join(dir, "COMPLETE")); !os.IsNotExist(e) {
		return nil, fmt.Errorf("restore the sealed backup to a new directory first: %w", domain.ErrDenied)
	}
	path := filepath.Join(dir, "state.sqlite")
	if _, e = os.Lstat(filepath.Join(dir, "POSTGRES")); !os.IsNotExist(e) {
		if profile == "" {
			return nil, fmt.Errorf("supply -postgres with the private TLS profile for this state directory: %w", domain.ErrDenied)
		}
		if _, e = os.Lstat(path); !os.IsNotExist(e) {
			return nil, domain.ErrConflict
		}
		return store.OpenMigrated(ctx, dir, profile)
	}
	if profile != "" {
		return nil, domain.ErrDenied
	}
	if !create {
		st, e := os.Lstat(path)
		if e != nil || !st.Mode().IsRegular() || st.Size() == 0 {
			return nil, fmt.Errorf("no Minka database at the selected path: %w", domain.ErrInvalid)
		}
	}
	return store.SQLite(ctx, path)
}
func displayArtifact(raw []byte) error {
	if len(raw) > 2<<20 || !utf8.Valid(raw) || domain.Sensitive(raw) {
		return domain.ErrDenied
	}
	for _, r := range string(raw) {
		if (unicode.IsControl(r) && r != '\n' && r != '\t') || unicode.Is(unicode.Bidi_Control, r) {
			return domain.ErrDenied
		}
	}
	_, e := os.Stdout.Write(raw)
	if e == nil && (len(raw) == 0 || raw[len(raw)-1] != '\n') {
		_, e = fmt.Println()
	}
	return e
}
func nextAction(r *store.Run) string {
	switch {
	case r.Terminal():
		return "terminal"
	case r.State == "reconcile" && r.Reason == "unknown_turn":
		return "inspect_worker_session"
	case r.State == "reconcile":
		return "inspect_effect"
	case r.State == "blocked" && r.ChangeRequest != "":
		return "submit_new_revision"
	case r.State == "blocked":
		return "review_block"
	case r.Profile.Target == "inbox":
		return "intake_only"
	case r.Active != "":
		return "worker_active"
	case r.Wait != nil && r.Wait.Node == "children":
		return "await_children"
	case r.Wait != nil && r.Wait.Kind != r.Wait.Node:
		return "await_event"
	case r.Wait != nil:
		return "review_approval"
	case r.Reason == "dependencies":
		return "await_dependencies"
	case r.RetryAt > 0:
		return "retry_when_due"
	case r.Workflow.Mode == "pilot":
		return "codex_run"
	default:
		return "resume"
	}
}
