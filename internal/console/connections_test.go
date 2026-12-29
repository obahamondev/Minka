package console

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type boundTransport func(*http.Request) (*http.Response, error)

func (fn boundTransport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }
func boundReply(status int, body string) (*http.Response, error) {
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
}
func installGrants(t *testing.T, grants ...trackerGrant) *TrackerBindings {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "private")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(grants)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "bindings.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	b, err := OpenTrackerBindings(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range grants {
		if err = os.WriteFile(filepath.Join(dir, g.Read), []byte("test-read\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if g.Create != "" {
			if err = os.WriteFile(filepath.Join(dir, g.Create), []byte("test-create\n"), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	return b
}
func ghProject(u client) (trackerGrant, Config, Draft, string) {
	u.t.Helper()
	w, p, path := u.project()
	cfg, d, _ := example(u.t)
	cfg.Tracker, cfg.Scope, cfg.Binding = "github", cfg.Repository, "issues"
	g := trackerGrant{Workspace: w, Project: p, Actor: u.id, Alias: cfg.Binding, Provider: cfg.Tracker, Scope: cfg.Scope, Resource: "73", Revision: 1, Read: "issues-read.ref"}
	u.call(200, path+"/configure", object{"expected_version": 0, "config": cfg})
	return g, cfg, d, path
}
func verifyRead(t *testing.T, r *http.Request, cfg Config) (*http.Response, error) {
	t.Helper()
	if r.Header.Get("Authorization") != "Bearer test-read" || r.Method != "GET" || r.URL.Host != "api.github.com" {
		t.Fatal("invalid read")
	}
	switch r.URL.RequestURI() {
	case "/repos/example/catalog":
		return boundReply(200, `{"id":73,"full_name":"example/catalog","has_issues":true}`)
	case "/repos/example/catalog/issues?state=all&per_page=1":
		return boundReply(200, "[]")
	case "/repos/example/catalog/git/ref/heads/main":
		return boundReply(200, `{"ref":"refs/heads/main","object":{"type":"commit","sha":"`+cfg.Base+`"}}`)
	}
	t.Fatal("unexpected path", r.URL)
	return nil, nil
}
func TestBindingsPerActor(t *testing.T) {
	a := setup(t)
	u := a.person("owner", true)
	g, cfg, d, path := ghProject(u)
	editor := a.person("editor", false)
	outsider := a.person("outsider", false)
	u.call(400, api+"/workspaces/"+g.Workspace+"/members", object{"name": editor.name, "role": "admin"})
	u.grant(g.Workspace, g.Project, "editor", 0, editor)
	input := object{"expected_version": 1}
	endpoint := path + "/connection"
	u.call(422, endpoint, input)
	a.bindings = installGrants(t, g)
	count := 0
	a.bindings.transport = boundTransport(func(r *http.Request) (*http.Response, error) {
		count++
		if u.call(200, endpoint, nil)["status"] != "checking" {
			t.Fatal("network operation ran inside a transaction")
		}
		return verifyRead(t, r, cfg)
	})
	outsider.call(404, endpoint, input)
	editor.call(422, endpoint, input)
	first := u.call(200, endpoint, input, "probe-key")
	again := u.call(200, endpoint, input, "probe-key")
	view := u.call(200, endpoint, nil)
	if first["probe_id"] != again["probe_id"] || count != 3 || view["status"] != "verified" || view["create_configured"] != false {
		t.Fatal("probe", count, view)
	}
	raw, _ := json.Marshal(view)
	if strings.Contains(string(raw), "test-read") || strings.Contains(string(raw), g.Read) {
		t.Fatal("credential leaked")
	}
	if editor.call(200, endpoint, nil)["status"] != "binding_required" {
		t.Fatal("cross user grant")
	}
	u.call(422, path+"/tickets/preview", object{"expected_version": 1, "draft": d})
	if u.call(200, api+"/onboarding", nil)["next"] != "read_only" {
		t.Fatal("read-only not conveyed")
	}
	if err := a.s.Close(); err != nil {
		t.Fatal(err)
	}
	reg := a.bindings
	a.open()
	a.bindings = reg
	if u.call(200, endpoint, nil)["status"] != "verified" {
		t.Fatal("probe did not survive restart")
	}
	now := time.Now().Add(11 * time.Minute)
	a.s.now = func() time.Time { return now }
	if u.call(200, endpoint, nil)["status"] != "expired" {
		t.Fatal("stale permission")
	}
	cfg.Base = strings.Repeat("f", 40)
	cfg.Branch = "main"
	g.Revision++
	a.bindings.grants[g.key()] = g
	if u.call(200, endpoint, nil)["status"] != "connection_required" {
		t.Fatal("new grant reused stale receipt")
	}
	u.call(200, endpoint, input)
	if u.call(200, endpoint, nil)["status"] != "scope_changed" {
		t.Fatal("moved branch accepted")
	}
}
func TestBindingReferences(t *testing.T) {
	g := trackerGrant{Workspace: rand.Text(), Project: rand.Text(), Actor: rand.Text(), Alias: "issues", Provider: "github", Scope: "example/service", Resource: "17", Revision: 1, Read: "reader.ref"}
	b := installGrants(t, g)
	path := filepath.Join(b.path, g.Read)
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := b.client(g, false); err == nil {
		t.Fatal("public file")
	}
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(path, filepath.Join(b.path, "other.ref")); err != nil {
		t.Fatal(err)
	}
	g.Read = "other.ref"
	if _, _, err := b.client(g, false); err == nil {
		t.Fatal("symlink")
	}
	g.Read = "../outside.ref"
	if g.valid() {
		t.Fatal("traversal")
	}
}
func TestControlMigrationPreservesIdentity(t *testing.T) {
	root := filepath.Join(t.TempDir(), "v1")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "console.sqlite")
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(schema + `PRAGMA application_id=0x4d4b4350; PRAGMA user_version=1; INSERT INTO users(id,name,created) VALUES('existing','existing',1);`); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var n int
	if err = s.db.QueryRow("SELECT count(*) FROM users WHERE id='existing' AND (SELECT user_version FROM pragma_user_version)=5").Scan(&n); err != nil || n != 1 {
		t.Fatal("migration", err)
	}
}
