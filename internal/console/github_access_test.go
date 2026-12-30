package console

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/loginprovider"
	"github.com/obahamondev/Minka/internal/telemetry"
	"golang.org/x/oauth2"
)

// Construct the real GitHub authorization request. Terminate the exchange
// in-process so neither the synthetic code nor the test verifier can leave.
type githubReturn struct {
	*loginprovider.Directory
	challenge string
	exchanges int
}

func (p *githubReturn) Finish(_ context.Context, name, code, nonce, verifier string) (loginprovider.Identity, error) {
	p.exchanges++
	if name != "github" || nonce != "" || code != "test-only" || oauth2.S256ChallengeFromVerifier(verifier) != p.challenge {
		return loginprovider.Identity{}, domain.ErrDenied
	}
	return loginprovider.Identity{Issuer: "https://github.com", Subject: "12345678"}, nil
}

// Exercise I1 and I2 across the same authenticated API. The command cache,
// SQLite control store and session checks are real. Both providers are isolated.
func TestGitHubAccessBoundaries(t *testing.T) {
	a := setup(t)
	dir := t.TempDir()
	secret, registration := filepath.Join(dir, "test.ref"), filepath.Join(dir, "login.json")
	raw, _ := json.Marshal(object{"github": object{"client_id": "test-client", "client_secret_file": secret}})
	if os.WriteFile(secret, []byte(rand.Text()), 0600) != nil || os.WriteFile(registration, raw, 0600) != nil {
		t.Fatal("registration")
	}
	directory, err := loginprovider.Open(t.Context(), registration, testOrigin)
	if err != nil {
		t.Fatal(err)
	}
	auth := &githubReturn{Directory: directory}
	a.providers = auth
	const commit = "0123456789abcdef0123456789abcdef01234567"
	var buf bytes.Buffer
	capture, err := telemetry.Observe(&buf, commit)
	if err != nil {
		t.Fatal(err)
	}
	defer capture.Close()
	a.capture = capture.Handler(a.Server)
	local, pw := linkClient(a, "test-owner", true)
	local.call(401, api+"/auth/link/github/start", object{"password": rand.Text()})
	if local.call(200, api+"/session", nil)["csrf"] != local.csrf {
		t.Fatal("denied link changed local session")
	}

	exchange := func(r *httptest.ResponseRecorder, link bool) string {
		t.Helper()
		var start struct {
			URL string `json:"authorization_url"`
		}
		if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &start) != nil {
			t.Fatal("start", r.Code)
		}
		target, e := url.Parse(start.URL)
		if e != nil || target.Scheme != "https" || target.Host != "github.com" || target.Path != "/login/oauth/authorize" {
			t.Fatal("authorization target")
		}
		q := target.Query()
		const back = testOrigin + api + "/auth/github/callback"
		if q.Has("scope") || q.Has("nonce") || q.Get("redirect_uri") != back || q.Get("state") == "" || q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == auth.challenge || link != (q.Get("prompt") == "select_account") {
			t.Fatal("authorization binding")
		}
		auth.challenge = q.Get("code_challenge")
		cookies := r.Result().Cookies()
		if len(cookies) != 1 || cookies[0].Name != challenge || !cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteLaxMode {
			t.Fatal("flow cookie")
		}
		deliver := func(state string) *httptest.ResponseRecorder {
			req := httptest.NewRequest("GET", back+"?code=test-only&state="+url.QueryEscape(state), nil)
			req.AddCookie(cookies[0])
			out := httptest.NewRecorder()
			a.ServeHTTP(out, req)
			return out
		}
		before := auth.exchanges
		if deliver("other").Code != 401 || auth.exchanges != before {
			t.Fatal("unbound exchange")
		}
		resp := deliver(q.Get("state"))
		if resp.Code != 303 || resp.Header().Get("Location") != api+"/auth/complete" || deliver(q.Get("state")).Code != 401 || auth.exchanges != before+1 {
			t.Fatal("callback or replay")
		}
		var token string
		for _, co := range resp.Result().Cookies() {
			if co.Name == sid {
				if !co.HttpOnly || !co.Secure || co.SameSite != http.SameSiteStrictMode || co.Domain != "" {
					t.Fatal("session cookie")
				}
				token = co.Value
			}
		}
		if (token == "") != link {
			t.Fatal("link and login confused")
		}
		return token
	}
	exchange(local.request("POST", api+"/auth/link/github/start", object{"password": pw}, ""), true)
	v := local.linkStatus()
	if v["linked"] != false || v["pending"] == nil {
		t.Fatal("implicit confirmation")
	}
	local.call(200, api+"/auth/link/github/confirm", object{"confirmation_id": v["pending"].(object)["confirmation_id"]})
	local.call(200, api+"/auth/logout", object{})
	local.call(401, api+"/session", nil)
	u := client{installation: a, id: local.id, name: local.name}
	u.token = exchange(u.request("POST", api+"/auth/github/start", object{}, ""), false)
	s := u.call(200, api+"/session", nil)
	if s["user"].(object)["id"] != local.id {
		t.Fatal("actor changed")
	}
	u.csrf = s["csrf"].(string)
	old := u
	rotated := u.request("POST", api+"/auth/renew", object{}, "")
	if rotated.Code != 200 {
		t.Fatal("renewal")
	}
	u.token = rotated.Result().Cookies()[0].Value
	old.call(401, api+"/session", nil)
	u.csrf = u.call(200, api+"/session", nil)["csrf"].(string)
	if u.csrf == old.csrf {
		t.Fatal("rotation retained CSRF")
	}

	g, cfg, draft, base := ghProject(u)
	if u.call(200, base+"/connection", nil)["status"] != "binding_required" {
		t.Fatal("OAuth implicitly granted repository access")
	}
	g.Repository, g.Branch, g.Base = cfg.Repository, cfg.Branch, cfg.Base
	source := &testTracker{t: t, title: "Test issue", body: "Test description", updated: "2026-01-01T00:00:00Z"}
	source.install(a, g)
	probe := u.call(200, base+"/connection", object{"expected_version": 1})["probe_id"]
	read := object{"expected_version": 1, "probe_id": probe, "confirm_read": true}
	sync := func() object {
		u.call(200, base+"/tracker/sync", read)
		page := u.call(200, base+"/tracker/sync", nil)
		if page["status"] != "synced" || len(page["items"].([]any)) != 1 {
			t.Fatal("expected one issue")
		}
		return page["items"].([]any)[0].(object)
	}
	obs := sync()
	in := object{"expected_version": 1, "probe_id": probe, "sync_id": obs["observed_in"], "id": obs["id"], "observed_revision": obs["revision"], "draft": draft}
	path := base + "/tracker/imports"
	in["preview_digest"], in["accepted"] = u.call(200, path+"/preview", in)["preview_digest"], true
	first := u.call(200, path, in, "single-intent")
	id := first["ticket"].(string)
	if first["tracker_write"] != false || first["execution_authorized"] != false || u.call(200, path, in, "single-intent")["ticket"] != id {
		t.Fatal("replayed import")
	}
	u.call(409, path, in, "different-intent")
	if sync()["ticket"] != id {
		t.Fatal("readback after import")
	}
	before := source.calls
	if err := os.Remove(filepath.Join(a.bindings.path, g.Read)); err != nil {
		t.Fatal(err)
	}
	if u.call(200, base+"/connection", nil)["status"] != "check_access" {
		t.Fatal("revoked reader still available")
	}
	u.call(422, base+"/tracker/sync", read)
	if before != source.calls || source.writes != 0 || u.linkStatus()["linked"] != true {
		t.Fatal("grant separation")
	}
	u.call(200, api+"/auth/logout", object{})
	u.call(401, api+"/session", nil)
	if capture.Close() != nil || a.s.Close() != nil {
		t.Fatal("seal")
	}
	w, err := telemetry.ReadHTTP(bytes.NewReader(buf.Bytes()), commit, "")
	if err != nil {
		t.Fatal(err)
	}
	scope := AccessScope{Workspace: g.Workspace, Project: g.Project, Actor: u.id, Login: "github"}
	identity, e := CollectAccess(t.Context(), a.root, scope, w)
	if e != nil || identity.LiveVerified || identity.Tracker != nil || identity.Login == nil || !identity.Login.Linked || identity.Login.Logouts != 1 || identity.Login.Renewals != 1 {
		t.Fatal("I1 evidence")
	}
	scope.Login, scope.Ticket, scope.Bindings = "", id, a.bindings.path
	reader, e := CollectAccess(t.Context(), a.root, scope, w)
	if e != nil || reader.LiveVerified || reader.Login != nil || reader.Tracker == nil || !reader.Tracker.Probe || !reader.Tracker.ReadBack || reader.Tracker.Action != "read_import" || reader.Proof == identity.Proof {
		t.Fatal("I2 evidence")
	}
}
