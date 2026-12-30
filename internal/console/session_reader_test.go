package console

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type withoutProviders struct{ *mockProvider }

func (withoutProviders) Names() []string { return nil }

func registeredReader(t *testing.T, g trackerGrant) string {
	t.Helper()
	b, err := json.Marshal([]trackerGrant{g})
	if err != nil {
		t.Fatal(err)
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil || os.Chmod(dir, 0700) != nil || os.WriteFile(filepath.Join(dir, "bindings.json"), b, 0600) != nil {
		t.Fatal("metadata")
	}
	return dir
}

func attachReader(t *testing.T, dir string, success bool) *TrackerBindings {
	t.Helper()
	in, out, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	if _, err = out.WriteString("github_" + "pat_" + "fixture00\n"); err != nil || out.Close() != nil {
		t.Fatal("pipe")
	}
	b, until, err := OpenSessionReader(dir, in)
	if success != (err == nil) || success && time.Until(until) <= 0 {
		t.Fatal("unexpected scope or deadline", err)
	}
	if b != nil {
		t.Cleanup(b.CloseSessionReader)
	}
	return b
}

func TestTemporaryReaderCustody(t *testing.T) {
	a := setup(t)
	u := a.person("reader", true)
	g, cfg, _, _ := ghProject(u)
	g.Branch, g.Base, g.Issue, g.Read = cfg.Branch, cfg.Base, testLimit(time.Now().Unix()), sessionRef
	dir := registeredReader(t, g)
	f, err := os.Open(filepath.Join(dir, "bindings.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, _, err := OpenSessionReader(dir, f); err == nil {
		t.Fatal("non-pipe accepted")
	}
	original := attachReader(t, dir, true)
	attachReader(t, dir, false)
	if b, err := OpenTrackerBindings(dir); err != nil || b.available(g.Read) {
		t.Fatal("session survived a reload")
	}
	if db, err := original.OpenReaderStore(t.Context(), a.root); err == nil {
		db.Close()
		t.Fatal("active server was shared")
	}
	key, err := original.keys(g, false)
	if err != nil || len(key.read) == 0 {
		t.Fatal("no scoped reader")
	}
	defer key.close()
	if _, err := original.keys(g, true); err == nil {
		t.Fatal("writer")
	}
	for _, p := range []string{"bindings.json", "reader.used"} {
		data, err := os.ReadFile(filepath.Join(dir, p))
		if err != nil || bytes.Contains(data, key.read) {
			t.Fatal("unexpected file content")
		}
	}
	if os.Rename(filepath.Join(dir, "bindings.json"), filepath.Join(dir, "withdrawn")) != nil || original.available(g.Read) {
		t.Fatal("withdrawal ineffective")
	}
	if _, err := original.keys(g, false); err == nil {
		t.Fatal("removed registration retained authority")
	}
	original.CloseSessionReader()
	if len(original.session.key) != 0 {
		t.Fatal("key retained")
	}
	for _, caseName := range []string{"expired", "too long", "publisher", "title", "disk", "general"} {
		h := g
		h.Issue = testLimit(time.Now().Unix())
		switch caseName {
		case "expired":
			h.Issue = testLimit(time.Now().Unix() - 2000)
		case "too long":
			h.Issue.Until++
		case "publisher":
			h.Create, h.Publisher = "sender.ref", 42
		case "title":
			h.ShowTitles = true
		case "general":
			h.Issue = nil
		}
		root := registeredReader(t, h)
		if caseName == "disk" && os.WriteFile(filepath.Join(root, sessionRef), []byte("never-read"), 0600) != nil {
			t.Fatal("setup")
		}
		attachReader(t, root, false)
	}
}

func TestReaderOnlyOneExistingInstallation(t *testing.T) {
	a := setup(t)
	u := a.person("tester", true)
	g, cfg, _, path := ghProject(u)
	g.Branch, g.Base, g.Issue, g.Read = cfg.Branch, cfg.Base, testLimit(time.Now().Unix()), sessionRef
	b := attachReader(t, registeredReader(t, g), true)
	for _, s := range []string{"/members", "/tickets/preview", "/tickets/confirm", "/guardrails/x/decision", "/inbox/x/decision", "/tickets/abc/publish", "/tickets/abc/guidance", "/tracker/sync/.."} {
		if b.session.allows("POST", path+s) {
			t.Fatal("operation outside scope", s)
		}
	}
	if b.session.allows("GET", strings.Replace(path, g.Workspace, "other", 1)+"/events") || b.session.allows("POST", api+"/auth/github/start") {
		t.Fatal("other scope allowed")
	}
	if err := a.s.Close(); err != nil {
		t.Fatal(err)
	}
	if db, err := b.OpenReaderStore(t.Context(), a.root); err == nil {
		db.Close()
		t.Fatal("inherited active login")
	}
	a.open()
	u.call(200, api+"/auth/logout", object{})
	if err := a.s.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := b.OpenReaderStore(t.Context(), a.root)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	only := withoutProviders{a.mock}
	if _, err := NewWithBindings(db, testOrigin, only, b); err == nil {
		t.Fatal("non-loopback")
	}
	if _, err := NewWithBindings(db, "https://127.0.0.1:12345", a.mock, b); err == nil {
		t.Fatal("OAuth enabled")
	}
	if _, err := NewWithBindings(db, "https://127.0.0.1:12345", only, b); err != nil {
		t.Fatal(err)
	}
	if _, err := db.issue(t.Context(), u.id, ""); err != nil {
		t.Fatal(err)
	}
	if err := b.EndReaderStore(db); err != nil {
		t.Fatal(err)
	}
	var sessions int
	if err := db.db.QueryRow("SELECT count(*) FROM sessions").Scan(&sessions); err != nil || sessions != 0 {
		t.Fatal("session left open")
	}
}
