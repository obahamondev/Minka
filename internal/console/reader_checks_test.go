package console

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/telemetry"
)

// Use the real HTTP handlers, CSRF, session, credential vault, SQLite and
// observer. The only provider is the non-networking transport from the browser test.
func TestReadChecksAndEvidenceAfterDenial(t *testing.T) {
	a := setup(t)
	u := a.person("tester", true)
	g, cfg, d, path := localReaderProject(u)
	g.Branch, g.Base, g.Issue, g.Read = cfg.Branch, cfg.Base, testLimit(time.Now().Unix()), sessionRef
	dir := registeredReader(t, g)
	a.bindings = attachReader(t, dir, true)
	source := &testTracker{t: t, g: g, read: "Bearer github_" + "pat_" + "fixture00", title: "Kept private", body: "Do not store this", updated: "2026-01-01T00:00:00Z"}
	net := &browserReader{transport: source}
	a.bindings.transport = net
	var buf bytes.Buffer
	commit := strings.Repeat("a", 40)
	window, e := telemetry.Observe(&buf, commit)
	if e != nil {
		t.Fatal(e)
	}
	defer window.Close()
	a.capture = window.Handler(a.Server)
	probe := u.call(200, path+"/connection", object{"expected_version": 1})["probe_id"]
	read := func() {
		u.call(200, path+"/tracker/sync", object{"expected_version": 1, "probe_id": probe, "confirm_read": true})
	}
	read()
	item := u.call(200, path+"/tracker/sync", nil)["items"].([]any)[0].(object)
	in := object{"expected_version": 1, "probe_id": probe, "sync_id": item["observed_in"], "id": item["id"], "observed_revision": item["revision"], "draft": d}
	post := path + "/tracker/imports"
	p := u.call(200, post+"/preview", in)
	in["accepted"] = true
	in["preview_digest"] = p["preview_digest"]
	verify := func(ticket, key string, expected int, classification string) {
		t.Helper()
		raw, _ := json.Marshal(in)
		r := httptest.NewRequest("POST", testOrigin+post, bytes.NewReader(raw))
		r.AddCookie(&http.Cookie{Name: sid, Value: u.token})
		r.Header.Set("Origin", testOrigin)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Idempotency-Key", key)
		r.Header.Set("X-CSRF-Token", u.csrf)
		r.Header.Set(checkHeader, ticket)
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != expected || w.Header().Get(checkHeader) != classification {
			t.Fatal("incorrect check result", w.Code)
		}
	}
	key := "confirm-or-recover"
	verify(g.Actor, key, 403, "") // no prior admission, never a way to create one
	ticket := u.call(200, post, in, key)["ticket"].(string)
	inspected := func() string {
		return u.call(200, path+"/tickets/"+ticket, nil)["ticket"].(object)["import_reference"].(string)
	}
	binding := inspected()
	verify(g.Project, key, 403, "")
	in["accepted"] = false
	verify(ticket, key, 403, "") // same key, tampered body
	in["accepted"] = true
	verify(ticket, key, 200, "replay")
	verify(ticket, "different-read-intent", 409, "duplicate")
	if source.calls != 6 {
		t.Fatal("checks contacted provider")
	}
	read()
	read() // fake provider revokes visibility
	if u.call(200, path+"/connection", nil)["status"] != "check_access" {
		t.Fatal("revocation missing")
	}
	u.call(422, path+"/tracker/sync", object{"expected_version": 1, "probe_id": probe, "confirm_read": true})
	if !domain.Digest(binding) || inspected() != binding {
		t.Fatal("access loss changed the original import")
	}
	u.call(200, api+"/auth/logout", object{})
	u.call(401, api+"/session", nil)
	if e := window.Close(); e != nil {
		t.Fatal(e)
	}
	a.bindings.CloseSessionReader()
	if e := a.s.Close(); e != nil {
		t.Fatal(e)
	}
	sealed, e := telemetry.ReadHTTP(bytes.NewReader(buf.Bytes()), commit, "")
	if e != nil {
		t.Fatal(e)
	}
	scope := AccessScope{Actor: g.Actor, Workspace: g.Workspace, Project: g.Project, Bindings: dir, SingleReader: true}
	audit := func(s AccessScope) (AccessEvidence, error) { return CollectAccess(t.Context(), a.root, s, sealed) }
	v, e := audit(scope)
	if e != nil {
		t.Fatal(e)
	}
	want := ReaderChecks{Probe: true, Replay: true, Conflict: true, LaterRead: true, LostAccess: true}
	if v.Tracker == nil {
		t.Fatal("no tracker receipt")
	}
	if v.Tracker.ImportReference != binding || v.Tracker.Receipt == binding {
		t.Fatal("sealed observation must reference the inspected import and have its own window proof")
	}
	if v.LiveVerified || v.Tracker.Probe || v.Tracker.ReadBack || v.Tracker.SingleReader == nil || *v.Tracker.SingleReader != want {
		t.Fatal("missing historical observation or restored current access", v.Tracker.SingleReader)
	}
	raw, _ := json.Marshal(v)
	for _, secret := range []string{g.Actor, g.Workspace, g.Project, ticket, source.read, g.Scope, source.title, "Do not store this", u.token, u.csrf, "X-Minka-Import-Check"} {
		if strings.Contains(buf.String()+string(raw), secret) {
			t.Fatal("private input in report")
		}
	}
	wrong := scope
	wrong.Project = g.Actor
	if _, e = audit(wrong); e == nil {
		t.Fatal("other project")
	}
	wrong = scope
	wrong.Ticket = ticket
	if _, e = audit(wrong); e == nil {
		t.Fatal("ambiguous scope")
	}
	if err := os.Remove(filepath.Join(dir, "reader.used")); err != nil {
		t.Fatal(err)
	}
	if _, e = audit(scope); e == nil {
		t.Fatal("missing session marker")
	}
}
