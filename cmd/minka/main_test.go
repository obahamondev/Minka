package main

import (
	"context"
	"errors"
	"flag"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/store"
	"os"
	"path/filepath"
	"testing"
)

func TestCLIApprovalResumeAndRestore(t *testing.T) {
	t.Chdir("../..")
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "private")
	if e := run(ctx, []string{"run", "-state", dir}); e != nil {
		t.Fatal(e)
	}
	db, e := store.SQLite(ctx, filepath.Join(dir, "state.sqlite"))
	if e != nil {
		t.Fatal(e)
	}
	ids, e := db.List(ctx)
	if e != nil || len(ids) != 1 {
		t.Fatal(e)
	}
	id := ids[0]
	before, e := db.Load(ctx, id)
	db.Close()
	if e != nil || before.Wait == nil {
		t.Fatal(e)
	}
	if e = run(ctx, []string{"approve", "-state", dir, "-id", id, "-subject", before.Wait.Subject}); e != nil {
		t.Fatal(e)
	}
	if e = run(ctx, []string{"resume", "-state", dir, "-id", id, "-until", "implement"}); e != nil {
		t.Fatal(e)
	}
	dest := filepath.Join(t.TempDir(), "restore")
	if e = run(ctx, []string{"backup", "-state", dir, "-out", dest}); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(filepath.Join(dest, "COMPLETE")); e != nil {
		t.Fatal(e)
	}
	if e = run(ctx, []string{"status", "-state", dest, "-id", id}); e == nil {
		t.Fatal("opened sealed backup as live state")
	}
	proof, e := store.VerifyBackup(ctx, dest, "")
	if e != nil {
		t.Fatal(e)
	}
	copyDir := filepath.Join(t.TempDir(), "live")
	if e = run(ctx, []string{"restore", "-from", dest, "-digest", proof.ID, "-out", copyDir}); e != nil {
		t.Fatal(e)
	}
	restored, e := store.SQLite(ctx, filepath.Join(copyDir, "state.sqlite"))
	if e != nil {
		t.Fatal(e)
	}
	after, e := restored.Load(ctx, id)
	restored.Close()
	if e != nil || after.Records["spec"] != before.Records["spec"] || !domain.Digest(after.Records["implement"].Output) {
		t.Fatal(e)
	}
	if e = run(ctx, []string{"show", "-state", copyDir, "-id", id, "-node", "implement", "-file", "candidate.json"}); e != nil {
		t.Fatal(e)
	}
}

func TestOperatorImportCommand(t *testing.T) {
	t.Chdir(t.TempDir())
	if e := run(t.Context(), []string{"import-pilot", "-h"}); !errors.Is(e, flag.ErrHelp) {
		t.Fatal("missing import-pilot command")
	}
	if e := run(t.Context(), []string{"import-pilot", "-packet", "unverified-file"}); e == nil || e.Error() != "check paths, destination and required pins" {
		t.Fatal("accepted an unbound observation")
	}
	if files, e := os.ReadDir("."); e != nil || len(files) != 0 {
		t.Fatal("unexpected state on rejected import")
	}
}
