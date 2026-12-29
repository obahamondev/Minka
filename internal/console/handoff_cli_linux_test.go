//go:build linux && handoff_cli

package console

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/worker"
)

// Run explicitly in a clean checkout with a populated Go cache. This builds
// the CLI under test, never a candidate or any code supplied by a ticket.
func TestHandoffReviewBinary(t *testing.T) {
	tmp := t.TempDir()
	bin := filepath.Join(tmp, "minka")
	build := exec.CommandContext(t.Context(), "go", "build", "-buildvcs=true", "-trimpath", "-mod=readonly", "-o", bin, "./cmd/minka")
	build.Dir = "../.."
	build.Env = append(os.Environ(), "GOPROXY=off", "GOWORK=off", "GOTOOLCHAIN=local")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatal("build controller", err, string(out))
	}
	head, err := exec.CommandContext(t.Context(), "git", "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	sha := strings.TrimSpace(string(head))
	f := reviewImport(t)
	if e := f.s.Close(); e != nil {
		t.Fatal(e)
	}
	s := f.scope
	// Only a metadata file exists. The socket, checkout and checker do not.
	profile := worker.Profile{Project: s.Project, Socket: filepath.Join(tmp, "absent.sock"), WorkDir: filepath.Join(tmp, "absent-work"),
		CheckerRoot: filepath.Join(tmp, "absent-checker"), Model: "synthetic-model", Account: "example-alias", Effort: "low",
		WorkerDigest: domain.Key("test worker"), CheckerDigest: domain.Key("test checker"), Toolchain: "go1.26.12"}
	file := filepath.Join(tmp, "review.json")
	save := func(p worker.Profile) {
		data, e := json.Marshal(p)
		if e != nil || os.WriteFile(file, data, 0600) != nil {
			t.Fatal("profile setup")
		}
	}
	save(profile)
	query := []string{"handoff-review", "-state", f.root, "-tracker-bindings", f.bindingsDir, "-worker", file,
		"-operator-ref", domain.Key("synthetic operator"), "-workspace", s.Workspace, "-project", s.Project, "-ticket", s.Ticket,
		"-actor", s.Creator, "-reviewer", s.Reviewer, "-revision", "1", "-revision-digest", s.RevisionDigest}
	run := func(want bool, extra ...string) []byte {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), bin, append(query, extra...)...)
		cmd.Dir = tmp
		cmd.Env = []string{"LANG=C"}
		stdout, e := cmd.Output()
		if want && e != nil {
			t.Fatal("expected a disabled receipt from a clean build", e)
		}
		if !want && (e == nil || len(stdout) > 0) {
			t.Fatal("unsafe receipt")
		}
		return stdout
	}
	image := func() string {
		var files []string
		if err := filepath.WalkDir(f.root, func(path string, d os.DirEntry, e error) error {
			if e != nil || d.IsDir() {
				return e
			}
			data, e := os.ReadFile(path)
			if e == nil {
				files = append(files, domain.Key(path, data))
			}
			return e
		}); err != nil {
			t.Fatal(err)
		}
		return domain.Key(files)
	}
	before := image()
	raw := run(true)
	var v map[string]any
	if domain.Strict(raw, &v) != nil || v["controller_sha"] != sha || v["status"] != "disabled" || v["execution_authorized"] != false ||
		v["live_verified"] != false || v["source_profile"] != "console-v1" || v["destination_profile"] != "codex-pilot-v1" || v["delivery"] != domain.Key("admission.v1", s.RevisionDigest) {
		t.Fatal("wrong receipt")
	}
	pin, ok := v["review_digest"].(string)
	if !ok || !domain.Digest(pin) {
		t.Fatal("missing review digest")
	}
	for _, value := range []string{s.Workspace, s.Project, s.Creator, s.Reviewer, s.Ticket, f.root, f.bindingsDir, profile.Account, profile.Socket, "/healthz", "test-read"} {
		if bytes.Contains(raw, []byte(value)) {
			t.Fatal("private value in receipt")
		}
	}
	if before != image() {
		t.Fatal("control or ledger mutated")
	}
	f.open()
	if n, e := f.Server.RecoverAdmissions(t.Context()); e != nil || n != 0 {
		t.Fatal("restart repeated admission", e)
	}
	if e := f.s.Close(); e != nil {
		t.Fatal(e)
	}
	before = image()
	if !bytes.Equal(run(true, "-expect", pin), raw) {
		t.Fatal("receipt changed across restart")
	}
	run(false, "-activate")
	run(false, "-expect", "")
	run(false, "-expect", domain.Key("wrong request"))
	run(false, "-reviewer", s.Creator)
	other := profile
	other.Account = "other-alias"
	save(other)
	run(false, "-expect", pin)
	other = profile
	other.Model = "different"
	save(other)
	run(false)
	save(profile)
	if err := os.Remove(filepath.Join(f.bindingsDir, f.grant.Read)); err != nil {
		t.Fatal(err)
	}
	run(false, "-expect", pin)
	if before != image() {
		t.Fatal("denial changed durable state")
	}
	entries, err := os.ReadDir(tmp)
	if err != nil || len(entries) != 2 {
		t.Fatal("unexpected workspace, socket or file")
	}
	t.Logf("synthetic controller=%s disabled review=%s original delivery recovered once, exact replay, revocation denied", sha, pin)
}
