package console

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/obahamondev/Minka/internal/domain"
)

func privateParent(t *testing.T) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil || os.Chmod(d, 0700) != nil {
		t.Fatal("private parent")
	}
	return d
}
func TestConsoleSnapshotReopensOnlyDurableState(t *testing.T) {
	a := setup(t)
	ctx := t.Context()
	u, password := linkClient(a, "owner", true)
	_, p, base := u.project()
	cfg, d, _ := example(t)
	path := u.publish(base, cfg, d)
	before := u.call(200, path, nil)["ticket"].(object)
	co := u.beginLink(password)
	anon := client{installation: a}
	anon.call(200, api+"/auth/google/start", object{})
	const marker = "one-use-verifier-must-not-survive"
	if _, e := a.s.db.Exec("UPDATE challenges SET verifier=?", marker); e != nil {
		t.Fatal(e)
	}
	if _, _, e := a.s.LoopbackTLS(); e != nil {
		t.Fatal(e)
	}
	root := a.root
	parent := privateParent(t)
	from, dest := filepath.Join(parent, "frozen"), filepath.Join(parent, "restored")
	if _, e := Snapshot(ctx, root, from); !errors.Is(e, domain.ErrBusy) {
		t.Fatal("active state copied", e)
	}
	if e := a.s.Close(); e != nil {
		t.Fatal(e)
	}
	original, e := controlBytes(filepath.Join(root, "console.sqlite"), io.Discard)
	if e != nil {
		t.Fatal(e)
	}
	proof, e := Snapshot(ctx, root, from)
	if e != nil || proof.Runs != 1 || proof.Ledgers != 1 || !domain.Digest(proof.Digest) {
		t.Fatal("snapshot", proof, e)
	}
	after, e := controlBytes(filepath.Join(root, "console.sqlite"), io.Discard)
	if e != nil || original != after {
		t.Fatal("backup modified source")
	}
	if _, e := Open(ctx, from); !errors.Is(e, domain.ErrDenied) {
		t.Fatal("archive opened for live use", e)
	}
	if got, e := VerifySnapshot(ctx, from, proof.Digest); e != nil || got != proof {
		t.Fatal("verification", e)
	}
	if _, e := RestoreSnapshot(ctx, from, domain.Key("wrong"), dest); e == nil {
		t.Fatal("accepted wrong digest")
	}
	if _, err := os.Lstat(dest); !os.IsNotExist(err) {
		t.Fatal("partial restore")
	}
	if got, e := RestoreSnapshot(ctx, from, proof.Digest, dest); e != nil || got != proof {
		t.Fatal("restore", e)
	}
	if _, e := RestoreSnapshot(ctx, from, proof.Digest, dest); !errors.Is(e, domain.ErrConflict) {
		t.Fatal("overwrite", e)
	}
	for _, dir := range []string{from, dest} {
		data, e := os.ReadFile(filepath.Join(dir, "console.sqlite"))
		if e != nil || bytes.Contains(data, []byte(marker)) || bytes.Contains(data, []byte(password)) {
			t.Fatal("transient secret copied")
		}
		for _, name := range []string{"loopback.key", "loopback.crt"} {
			if _, err := os.Lstat(filepath.Join(dir, name)); !os.IsNotExist(err) {
				t.Fatal("operator TLS material copied")
			}
		}
	}
	a.root = dest
	a.open()
	u.call(http.StatusUnauthorized, api+"/session", nil)
	if a.linkReturn(co, "").Code != 401 || a.mock.calls != 0 {
		t.Fatal("resumed an unconfirmed link")
	}
	for _, table := range []string{"sessions", "challenges", "identity_links", "connections"} {
		var n int
		if e := a.s.db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); e != nil || n != 0 {
			t.Fatal("authority copied", table)
		}
	}
	w := anon.request("POST", api+"/auth/login", object{"name": u.name, "password": password}, "")
	if w.Code != 200 {
		t.Fatal("restored user cannot log in", w.Code)
	}
	u.token = w.Result().Cookies()[0].Value
	u.csrf = domain.Key("csrf.v1", u.token)
	current := u.call(200, path, nil)["ticket"].(object)
	if current["run_id"] != before["run_id"] || current["revision_digest"] != before["revision_digest"] {
		t.Fatal("restored a different run")
	}
	if n, e := a.RecoverAdmissions(ctx); e != nil || n != 0 {
		t.Fatal("replayed completed admission", n, e)
	}
	if got := u.call(200, base+"/snapshot", nil); len(got["tickets"].([]any)) != 1 {
		t.Fatal("ticket lost")
	}
	if u.call(200, path+"/activity", nil)["events"] == nil {
		t.Fatal("ledger unavailable")
	}
	// Corrupt only the disposable test archive. Verify before any cutover.
	if e := os.WriteFile(filepath.Join(from, "runs-"+p, "state.sqlite"), []byte("incomplete"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := VerifySnapshot(ctx, from, proof.Digest); e == nil {
		t.Fatal("tampered child ledger accepted")
	}
	if _, e := RestoreSnapshot(ctx, from, proof.Digest, filepath.Join(parent, "other")); e == nil {
		t.Fatal("activated tampered ledger")
	}
}
func TestSnapshotRejectsUnknownSources(t *testing.T) {
	parent := privateParent(t)
	source := filepath.Join(parent, "control")
	target := filepath.Join(parent, "sealed")
	s, err := Open(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	if e := s.Close(); e != nil {
		t.Fatal(e)
	}
	if _, e := Snapshot(t.Context(), source, filepath.Join(source, "nested")); e == nil {
		t.Fatal("nested backup")
	}
	link := filepath.Join(parent, "alias")
	if e := os.Symlink(source, link); e != nil {
		t.Fatal(e)
	}
	if _, e := Snapshot(t.Context(), link, target); e == nil {
		t.Fatal("followed alias")
	}
	if e := os.Mkdir(filepath.Join(source, "runs-"+strings.Repeat("a", 26)), 0700); e != nil {
		t.Fatal(e)
	}
	if _, e := Snapshot(t.Context(), source, target); e == nil {
		t.Fatal("orphan ledger discarded")
	}
	if _, e := os.Lstat(target); !os.IsNotExist(e) {
		t.Fatal("published partial archive")
	}
}
