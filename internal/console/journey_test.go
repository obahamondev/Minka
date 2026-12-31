package console

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/loginprovider"
	"github.com/obahamondev/Minka/internal/phase"
)

const testOrigin = "https://console.test"

type mockProvider struct{ calls int }

func (*mockProvider) Names() []string { return []string{"google"} }
func (*mockProvider) Begin(name string) (loginprovider.Flow, error) {
	if name != "google" {
		return loginprovider.Flow{}, domain.ErrInvalid
	}
	return loginprovider.Flow{State: "test-state", Nonce: "one", Verifier: "two", URL: "https://accounts.google.com"}, nil
}
func (m *mockProvider) Finish(_ context.Context, p, code, n, v string) (loginprovider.Identity, error) {
	m.calls++
	if p != "google" || code != "authorized" || n != "one" || v != "two" {
		return loginprovider.Identity{}, domain.ErrDenied
	}
	return loginprovider.Identity{Issuer: "https://accounts.google.com", Subject: "123456"}, nil
}

type installation struct {
	*Server
	t       *testing.T
	root    string
	mock    *mockProvider
	capture http.Handler
}

func (a *installation) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if a.capture != nil {
		a.capture.ServeHTTP(w, r)
		return
	}
	a.Server.ServeHTTP(w, r)
}

func setup(t *testing.T) *installation {
	t.Helper()
	a := &installation{t: t, root: filepath.Join(t.TempDir(), "control"), mock: &mockProvider{}}
	a.open()
	t.Cleanup(func() { a.s.Close() })
	return a
}
func (a *installation) open() {
	db, e := Open(a.t.Context(), a.root)
	if e != nil {
		a.t.Fatal(e)
	}
	a.Server, e = New(db, testOrigin, a.mock)
	if e != nil {
		a.t.Fatal(e)
	}
}

type client struct {
	*installation
	token, csrf, id, name string
}

func (u client) request(method, path string, body any, key string) *httptest.ResponseRecorder {
	var raw []byte
	if body != nil {
		raw, _ = json.Marshal(body)
	}
	r := httptest.NewRequest(method, testOrigin+path, bytes.NewReader(raw))
	if u.token != "" {
		r.AddCookie(&http.Cookie{Name: sid, Value: u.token})
	}
	if method == "POST" {
		r.Header.Set("Origin", testOrigin)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-CSRF-Token", u.csrf)
		if key != "" {
			r.Header.Set("Idempotency-Key", key)
		}
	}
	w := httptest.NewRecorder()
	u.ServeHTTP(w, r)
	return w
}
func (u client) call(status int, path string, body any, keys ...string) object {
	u.t.Helper()
	key := rand.Text()
	if len(keys) > 0 {
		key = keys[0]
	}
	method := "POST"
	if body == nil {
		method = "GET"
	}
	w := u.request(method, path, body, key)
	if w.Code != status {
		u.t.Fatalf("%s %s got %d want %d", method, path, w.Code, status)
	}
	var out object
	if json.Unmarshal(w.Body.Bytes(), &out) != nil {
		u.t.Fatal("non-JSON response", path)
	}
	return out
}
func (a *installation) person(name string, first bool) client {
	a.t.Helper()
	pw := []byte(rand.Text())
	defer clear(pw)
	user, e := a.s.CreateUser(a.t.Context(), name, pw, first)
	if e != nil {
		a.t.Fatal(e)
	}
	u := client{installation: a, name: name, id: user.ID}
	// Login with the first account. Other clients exercise the actual session
	// store without repeatedly deriving password verifiers in each scenario.
	if first {
		w := u.request("POST", api+"/auth/login", object{"name": name, "password": string(pw)}, "")
		var s session
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &s) != nil || s.User.ID != user.ID {
			a.t.Fatal("login", w.Code)
		}
		co := w.Result().Cookies()[0]
		if co.Name != sid || !co.HttpOnly || !co.Secure || co.SameSite != http.SameSiteStrictMode || co.Path != "/" || co.Domain != "" {
			a.t.Fatal("cookie attributes")
		}
		u.token, u.csrf = co.Value, s.CSRF
	} else {
		s, e := a.s.issue(a.t.Context(), user.ID, "")
		if e != nil {
			a.t.Fatal(e)
		}
		u.token, u.csrf = s.token, s.CSRF
	}
	return u
}
func TestRootReferrerCannotReplaceExactPostOrigin(t *testing.T) {
	a := setup(t)
	for _, origins := range [][]string{nil, {"null"}, {"https://other.invalid"}, {testOrigin, testOrigin}} {
		r := httptest.NewRequest("POST", testOrigin+api+"/auth/login", strings.NewReader("{}"))
		r.Header.Set("Referer", testOrigin+"/")
		r.Header.Set("Content-Type", "application/json")
		for _, origin := range origins {
			r.Header.Add("Origin", origin)
		}
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != 403 || w.Header().Get("Referrer-Policy") != "no-referrer" {
			t.Fatalf("weak origin or referrer policy for %q", origins)
		}
	}
}

func TestCredentialsAndCallback(t *testing.T) {
	a := setup(t)
	anon := client{installation: a}
	anon.call(503, "/readyz", nil)
	anon.call(401, api+"/session", nil)
	if _, e := a.s.CreateUser(t.Context(), "user", []byte(rand.Text()), false); !errors.Is(e, domain.ErrConflict) {
		t.Fatal(e)
	}
	owner := a.person("owner", true)
	if _, e := a.s.CreateUser(t.Context(), "another", []byte(rand.Text()), true); !errors.Is(e, domain.ErrConflict) {
		t.Fatal(e)
	}
	bad := owner
	bad.csrf = "invalid"
	bad.call(403, api+"/auth/logout", object{})
	r := httptest.NewRequest("POST", testOrigin+api+"/auth/login", strings.NewReader("{}"))
	r.Header.Set("Origin", "https://other.invalid")
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal("foreign origin")
	}
	w = owner.request("POST", api+"/auth/renew", object{}, "")
	var sess session
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &sess) != nil || sess.CSRF == owner.csrf {
		t.Fatal("rotation")
	}
	owner.call(401, api+"/session", nil)
	owner.token = w.Result().Cookies()[0].Value
	owner.csrf = sess.CSRF
	owner.call(200, api+"/auth/logout", object{})
	owner.call(401, api+"/session", nil)
	start := anon.request("POST", api+"/auth/google/start", object{}, "")
	co := start.Result().Cookies()[0]
	callback := func(p, val string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", testOrigin+api+"/auth/"+p+"/callback?code=authorized&state=test-state", nil)
		r.AddCookie(&http.Cookie{Name: challenge, Value: val})
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		return w
	}
	if callback("google", "wrong").Code != 401 || callback("github", co.Value).Code != 401 || a.mock.calls != 0 {
		t.Fatal("unbound exchange")
	}
	if callback("google", co.Value).Code != 401 || a.mock.calls != 1 {
		t.Fatal("unlinked identity accepted")
	}
	if e := a.s.Link(t.Context(), "owner", loginprovider.Identity{Issuer: "https://accounts.google.com", Subject: "123456"}); e != nil {
		t.Fatal(e)
	}
	start = anon.request("POST", api+"/auth/google/start", object{}, "")
	co = start.Result().Cookies()[0]
	w = callback("google", co.Value)
	if w.Code != 303 || w.Header().Get("Location") != api+"/auth/complete" || callback("google", co.Value).Code != 401 || a.mock.calls != 2 {
		t.Fatal("replay or callback disclosure", w.Code)
	}
	if landing := anon.call(200, w.Header().Get("Location"), nil); landing["next"] != api+"/session" || len(landing) != 1 {
		t.Fatal("cross-site return exposed session")
	}
	for _, v := range w.Result().Cookies() {
		if v.Name == sid {
			owner.token = v.Value
		}
	}
	owner.call(200, api+"/session", nil)
	if e := a.s.Revoke(t.Context(), owner.name); e != nil {
		t.Fatal(e)
	}
	owner.call(401, api+"/session", nil)
	a.s.now = func() time.Time { return time.Now().Add(61 * time.Second) }
	for range 8 {
		anon.call(401, api+"/auth/login", object{})
	}
	anon.call(429, api+"/auth/login", object{})
}

func example(t *testing.T) (Config, Draft, phase.Design) {
	t.Helper()
	var d phase.Design
	var p phase.Policy
	for name, out := range map[string]any{"design": &d, "policy": &p} {
		raw, e := os.ReadFile("../../testdata/catalog-" + name + ".json")
		if e != nil || domain.Strict(raw, out) != nil {
			t.Fatal(e)
		}
	}
	cfg := Config{Tracker: "local", Repository: "example/catalog", Branch: "main", Base: d.Base, Model: "operator-choice", Target: d.Target, Build: d.Build, Approval: "manual", MaxTurns: d.Budget.Turns, MaxSeconds: d.Budget.Seconds, MaxTokens: *d.Budget.Tokens, Checks: p.AllowedChecks, Files: p.AllowedFiles}
	draft := Draft{Title: "Catalog", Context: "A synthetic catalog", Requirements: []string{d.Requirement}}
	for _, c := range d.Criteria {
		draft.Criteria = append(draft.Criteria, c.Expected)
	}
	return cfg, draft, d
}
func (u client) project() (string, string, string) {
	u.t.Helper()
	if u.call(200, api+"/onboarding", nil)["next"] != "create_or_select_workspace" {
		u.t.Fatal("onboarding")
	}
	w := u.call(200, api+"/workspaces", object{"name": "Demo"}, "workspace-01")["workspace"].(string)
	if w != u.call(200, api+"/workspaces", object{"name": "Demo"}, "workspace-01")["workspace"] {
		u.t.Fatal("duplicate workspace")
	}
	u.call(409, api+"/workspaces", object{"name": "Other"}, "workspace-01")
	base := api + "/workspaces/" + w
	p := u.call(200, base+"/projects", object{"name": "Catalog"})["project"].(string)
	return w, p, base + "/projects/" + p
}
func (u client) publish(base string, cfg Config, d Draft) string {
	u.t.Helper()
	settings := object{"config": cfg, "expected_version": 0}
	u.call(200, base+"/configure", settings)
	u.call(409, base+"/configure", settings)
	v := u.call(200, base+"/tickets/preview", object{"expected_version": 1, "draft": d})
	if u.call(200, api+"/onboarding", nil)["preview"] != v["digest"] {
		u.t.Fatal("preview did not persist")
	}
	confirm := object{"digest": v["digest"]}
	id := u.call(200, base+"/tickets/confirm", confirm, "confirm-key")["ticket"].(string)
	if u.call(200, base+"/tickets/confirm", confirm)["ticket"] != id {
		u.t.Fatal("double confirm")
	}
	return base + "/tickets/" + id
}
func (v client) grant(w, p, role string, version int, user client) {
	var projects []string
	if role == "viewer" || role == "editor" {
		projects = []string{p}
	}
	v.call(200, api+"/workspaces/"+w+"/members", object{"name": user.name, "role": role, "projects": projects, "expected_version": version})
}

func TestWorkspaceSelectionIsPrivateAndResumable(t *testing.T) {
	a := setup(t)
	owner := a.person("builder", true)
	viewer := a.person("reviewer", false)
	w, p, base := owner.project()
	selectWS := api + "/workspaces/" + w + "/select"
	viewer.call(404, selectWS, object{})
	owner.grant(w, p, "viewer", 0, viewer)
	viewer.call(400, selectWS, object{"project": p})
	viewer.call(200, selectWS, object{}, "choose-existing")
	resume := viewer.call(200, api+"/onboarding", nil)
	if resume["workspace"] != w || resume["project"] != nil || resume["next"] != "create_or_select_project" || resume["role"] != "viewer" {
		t.Fatal("workspace-only selection leaked a project or role")
	}
	viewer.call(200, base+"/select", object{})
	// Retrying an older write after the project was selected must not clear that project.
	viewer.call(200, selectWS, object{}, "choose-existing")
	if viewer.call(200, api+"/onboarding", nil)["project"] != p {
		t.Fatal("stale selection replay changed project")
	}
	viewer.call(200, selectWS, object{})
	if viewer.call(200, api+"/onboarding", nil)["project"] != nil || owner.call(200, api+"/onboarding", nil)["project"] != p {
		t.Fatal("moving back to workspace must clear only this member's selection")
	}
	owner.grant(w, p, "remove", 1, viewer)
	viewer.call(404, selectWS, object{}, "choose-existing")
	if viewer.call(200, api+"/onboarding", nil)["next"] != "create_or_select_workspace" {
		t.Fatal("revoked workspace persisted")
	}
}

func TestScopedJourney(t *testing.T) {
	a := setup(t)
	owner := a.person("builder", true)
	other := a.person("reviewer", false)
	w, p, base := owner.project()
	cfg, draft, d := example(t)
	path := owner.publish(base, cfg, draft)
	item := owner.call(200, path, nil)
	ticket := item["ticket"].(map[string]any)
	digest := ticket["revision_digest"]
	if item["run_state"] != "queued" || item["worker_authorized"] != false || item["issue_url"] != nil || !domain.Digest(ticket["run_id"].(string)) {
		t.Fatal("not admitted to the real local inbox")
	}
	snap := owner.call(200, base+"/snapshot", nil)
	if len(snap["tickets"].([]any)) != 1 || len(snap["phases"].([]any)) != 7 {
		t.Fatal("wrong board")
	}
	cursor := snap["cursor"].(string)
	other.call(404, base+"/snapshot", nil)
	other.call(404, path, nil)
	other.call(404, base+"/events?once=1", nil)
	other.call(404, base+"/inbox", nil)
	owner.grant(w, p, "viewer", 0, other)
	other.call(200, path, nil)
	other.call(403, base+"/tickets/preview", object{})
	newp := owner.call(200, api+"/workspaces/"+w+"/projects", object{"name": "Private"})["project"].(string)
	otherBase := api + "/workspaces/" + w + "/projects/" + newp
	other.call(404, otherBase+"/snapshot", nil)
	other.call(404, otherBase+"/events?once=1", nil)
	owner.call(410, otherBase+"/events?once=1&cursor="+url.QueryEscape(cursor), nil)
	owner.call(410, base+"/events?once=1&cursor="+w+"."+p+".999999", nil)
	d.Project = p
	submission := object{"origin": "manual", "revision": 1, "revision_digest": digest, "policy_digest": item["plan"].(map[string]any)["digest"], "design": d}
	pending := owner.call(200, path+"/designs", submission)
	subj := pending["subject"]
	links := pending["proposal"].(map[string]any)["links"].(map[string]any)
	reader := links["reader"].(string)
	if owner.request("GET", reader, nil, "").Header().Get("X-Minka-Manifest") != links["manifest"] {
		t.Fatal("manifest not pinned")
	}
	if w := other.request("GET", links["reader_es"].(string), nil, ""); w.Code != 200 || !strings.Contains(w.Body.String(), "Diseño propuesto") {
		t.Fatal("authorized reader", w.Code)
	}
	other.call(404, strings.Replace(reader, base, otherBase, 1), nil)
	other.call(404, strings.Replace(reader, "review.html", "session.json", 1), nil)
	d.Decision = "An unapproved substitution"
	submission["design"] = d
	owner.call(409, path+"/designs", submission)
	events := other.request("GET", base+"/events?once=1&cursor="+url.QueryEscape(cursor), nil, "")
	if events.Code != 200 || !strings.Contains(events.Body.String(), "manual_design_imported") || strings.Contains(events.Body.String(), draft.Context) || strings.Contains(events.Body.String(), "revision_recorded") {
		t.Fatal("event replay or disclosure")
	}
	owner.grant(w, p, "remove", 1, other)
	other.call(404, reader, nil)
	other.call(404, base+"/events?once=1", nil)
	owner.grant(w, p, "admin", 2, other)
	route := base + "/inbox/" + pending["id"].(string) + "/decision"
	decision := object{"subject": subj, "revision": 1, "decision": "approve", "reason": "Reviewed all four views"}
	owner.call(403, route, decision)
	decision["subject"] = domain.Key("different manifest")
	other.call(409, route, decision)
	decision["subject"] = subj
	// A pinned request alone cannot substitute for the artifact the reviewer saw.
	other.call(409, route, decision)
	decision["manifest_digest"] = domain.Key("another artifact")
	other.call(409, route, decision)
	decision["manifest_digest"] = links["manifest"]
	if other.call(200, route, decision)["execution_authorized"] != false {
		t.Fatal("manual review granted execution")
	}
	clarify := object{"revision": 1, "revision_digest": digest, "message": "What is the current acceptance contract?"}
	if owner.call(200, path+"/guidance", clarify)["continued"] != false {
		t.Fatal("a clarification ran a worker")
	}
	clarify["message"] = "I want to change the error response"
	ask := owner.call(200, path+"/guidance", clarify)["request"].(map[string]any)
	ans := object{"subject": ask["subject"], "revision": 1, "decision": "answer", "reason": "Clarify my request", "answer": "change_criteria"}
	answerPath := base + "/inbox/" + ask["id"].(string) + "/decision"
	other.call(403, answerPath, ans)
	owner.call(200, answerPath, ans)
	owner.call(409, answerPath, ans)
	clarify["after"] = append([]string{draft.Criteria[0], "Missing item returns an explicit error"}, draft.Criteria[2:]...)
	clarify["restart_node"] = "implement"
	clarify["justification"] = "A more specific error should be visible"
	other.call(403, path+"/guidance", clarify)
	intent := owner.call(200, path+"/guidance", clarify)
	if intent["next"] != "provide_design" || intent["request"] != nil || intent["before"] != links["manifest"] {
		t.Fatal("changed a reviewed design without a draft")
	}
	clarify["proposed_design"] = d
	owner.call(403, path+"/guidance", clarify)
	d.Revision = "r2"
	d.Decision = "Document the missing-item result and preserve compatibility."
	d.Criteria[1].Expected = "Missing item returns an explicit error"
	d.Review.Overview.Journeys[0].Output = "Explicit error on a missing item"
	d.Review.Architecture.Nodes[1].Purpose = "Emit a clear missing-item response."
	d.Review.Architecture.Edges[0].Purpose = "Return a uniform missing-item response."
	d.Review.Stores[0].Entities[0].Fields[0].Constraint = "Retain a stable catalog identifier."
	clarify["proposed_design"] = d
	change := owner.call(200, path+"/guidance", owner.acceptChange(path, clarify))["request"].(map[string]any)
	staged := change["proposal"].(map[string]any)["package"].(map[string]any)
	diff := staged["diff"].(map[string]any)
	impact := diff["impact"].(map[string]any)
	if len(impact["replan_tasks"].([]any)) != 2 || len(impact["affected_checks"].([]any)) != 3 || impact["incremental_debt"] != nil {
		t.Fatal("missing scope impact or invented debt")
	}
	kinds := map[string]bool{}
	for _, v := range diff["changes"].([]any) {
		kinds[v.(map[string]any)["kind"].(string)] = true
	}
	for _, k := range []string{"technical", "node", "edge", "data_store", "journey"} {
		if !kinds[k] {
			t.Fatal("missing", k)
		}
	}
	if diff["before"] != links["manifest"] || diff["after"] != staged["manifest_digest"] {
		t.Fatal("unbound candidate")
	}
	candidateURL := staged["links"].(map[string]any)["reader"].(string)
	if w := other.request("GET", candidateURL, nil, ""); w.Code != 200 || w.Header().Get("X-Minka-Manifest") != staged["manifest_digest"] || !strings.Contains(w.Body.String(), "Explicit error on a missing item") {
		t.Fatal("reviewer cannot inspect candidate", w.Code)
	}
	owner.call(404, strings.Replace(candidateURL, base, otherBase, 1), nil)
	other.call(404, strings.Replace(candidateURL, staged["manifest_digest"].(string), links["manifest"].(string), 1), nil)
	if owner.call(200, path, nil)["review"].(map[string]any)["manifest"] != links["manifest"] {
		t.Fatal("proposal modified current design")
	}
	if change["proposal"].(map[string]any)["impact"].(map[string]any)["restart_node"] != "spec" {
		t.Fatal("insufficient invalidation")
	}
	delete(decision, "manifest_digest")
	decision["subject"] = change["subject"]
	approval := base + "/inbox/" + change["id"].(string) + "/decision"
	other.call(409, approval, decision)
	decision["manifest_digest"] = links["manifest"]
	other.call(409, approval, decision)
	decision["manifest_digest"] = staged["manifest_digest"]
	owner.call(403, approval, decision)
	approved := other.call(200, approval, decision, "change-approve")
	if approved["execution_authorized"] != false || approved["review"].(map[string]any)["manifest"] != staged["manifest_digest"] {
		t.Fatal("approved a different candidate")
	}
	other.call(200, approval, decision, "change-approve")
	other.call(404, candidateURL, nil)
	other.call(409, approval, decision)
	owner.call(409, path+"/guidance", clarify)
	if e := a.s.Close(); e != nil {
		t.Fatal(e)
	}
	a.open()
	prev := owner.call(200, path+"?revision=1", nil)
	head := owner.call(200, path, nil)
	if prev["run_state"] != "superseded" || head["run_state"] != "queued" || head["review"].(map[string]any)["manifest"] != staged["manifest_digest"] || ticket["run_id"] == head["ticket"].(map[string]any)["run_id"] {
		t.Fatal("revision history")
	}
	if len(owner.call(200, path+"/revisions", nil)["revisions"].([]any)) != 2 || owner.request("GET", reader, nil, "").Code != 200 {
		t.Fatal("lost prior evidence")
	}
	submission["revision"] = 2
	submission["revision_digest"] = head["ticket"].(map[string]any)["revision_digest"]
	submission["design"] = d
	req := owner.call(200, path+"/designs", submission)
	if req["subject"] != change["subject"] || req["status"] != "approved" {
		t.Fatal("reopened approved review")
	}
	d.Decision = "A different revision"
	submission["design"] = d
	owner.call(409, path+"/designs", submission)
}

func TestAdmissionRecovery(t *testing.T) {
	a := setup(t)
	u := a.person("owner", true)
	w, p, base := u.project()
	cfg, d, _ := example(t)
	path := u.publish(base, cfg, d)
	row := u.call(200, path, nil)["ticket"].(map[string]any)
	// Simulate only the lost console acknowledgement after store.Admit.
	if _, e := a.s.db.Exec("UPDATE admissions SET status='pending',run_id=NULL WHERE workspace=? AND project=?", w, p); e != nil {
		t.Fatal(e)
	}
	var group sync.WaitGroup
	errs := make(chan error, 2)
	for range 2 {
		group.Go(func() { _, e := a.Reconcile(t.Context(), 2); errs <- e })
	}
	group.Wait()
	close(errs)
	for e := range errs {
		if e != nil {
			t.Fatal(e)
		}
	}
	if run := u.call(200, path, nil)["ticket"].(map[string]any)["run_id"]; run != row["run_id"] {
		t.Fatal("run was duplicated")
	}
	var count int
	ledger, e := sql.Open("sqlite3", fmt.Sprintf("file:%s?mode=ro", filepath.Join(a.root, "runs-"+p, "state.sqlite")))
	if e != nil {
		t.Fatal(e)
	}
	defer ledger.Close()
	if e = ledger.QueryRow("SELECT count(*) FROM runs").Scan(&count); e != nil || count != 1 {
		t.Fatal("replay", count, e)
	}
	if e = ledger.QueryRow("SELECT count(*) FROM attempts").Scan(&count); e != nil || count != 0 {
		t.Fatal("unexpected worker attempt", e, count)
	}
	cfg.Tracker = "github"
	cfg.Binding = "unconfigured"
	cfg.Scope = cfg.Repository
	reviewer := a.person("policy-reviewer", false)
	u.grant(w, p, "admin", 0, reviewer)
	reviewPath, decision := u.proposePolicy(base, cfg)
	reviewer.call(200, reviewPath, decision)
	u.call(422, base+"/tickets/preview", object{"expected_version": 2, "draft": d})
}
func TestSchemaAndExpiry(t *testing.T) {
	a := setup(t)
	u := a.person("owner", true)
	_, _, base := u.project()
	cfg, d, _ := example(t)
	u.call(200, base+"/configure", object{"expected_version": 0, "config": cfg})
	p := u.call(200, base+"/tickets/preview", object{"expected_version": 1, "draft": d})
	future := time.Now().Add(16 * time.Minute)
	a.s.now = func() time.Time { return future }
	u.call(409, base+"/tickets/confirm", object{"digest": p["digest"]})
	if u.call(200, api+"/onboarding", nil)["next"] != "refresh_preview" {
		t.Fatal("lost or active expired preview")
	}
	future = future.Add(time.Hour)
	u.call(401, base+"/snapshot", nil)
	if _, e := a.s.db.Exec("PRAGMA user_version=99"); e != nil {
		t.Fatal(e)
	}
	if _, e := Open(t.Context(), a.root); e == nil {
		t.Fatal("newer schema accepted")
	}
}

func TestRevocationCancelsPendingReview(t *testing.T) {
	a := setup(t)
	owner := a.person("owner", true)
	editor := a.person("editor", false)
	w, p, base := owner.project()
	cfg, d, _ := example(t)
	owner.call(200, base+"/configure", object{"config": cfg, "expected_version": 0})
	owner.grant(w, p, "editor", 0, editor)
	preview := editor.call(200, base+"/tickets/preview", object{"expected_version": 1, "draft": d})
	id := editor.call(200, base+"/tickets/confirm", object{"digest": preview["digest"]})["ticket"].(string)
	url := base + "/tickets/" + id
	scope := editor.call(200, url, nil)["ticket"].(map[string]any)
	body := object{"revision": 1, "revision_digest": scope["revision_digest"], "message": "Use error codes", "restart_node": "spec", "justification": "Readability"}
	ask := func() (string, object) {
		req := editor.call(200, url+"/guidance", editor.acceptChange(url, body))["request"].(map[string]any)
		return base + "/inbox/" + req["id"].(string) + "/decision", object{"subject": req["subject"], "decision": "approve", "revision": 1, "reason": "Reviewed the request"}
	}
	route, decision := ask()
	owner.grant(w, p, "viewer", 1, editor)
	owner.grant(w, p, "editor", 2, editor)
	owner.call(409, route, decision)
	if current := owner.call(200, url, nil)["ticket"].(map[string]any); current["revision_digest"] != scope["revision_digest"] {
		t.Fatal("stale proposal survived revocation")
	}
	route, decision = ask()
	owner.call(200, route, decision)
	history := owner.call(200, url+"/revisions", nil)["revisions"].([]any)
	if len(history) != 2 || history[0].(map[string]any)["author"] != editor.id {
		t.Fatal("reviewer claimed authorship")
	}
}
