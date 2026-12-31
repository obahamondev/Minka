package console

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// This test-only transport never falls through to a real provider. The installed
// control plane, login, database, polling, import and policy code run unchanged.
type browserReader struct {
	mu              sync.Mutex
	transport       *testTracker
	pages, rejected int
	scopedReads     int
}

func (r *browserReader) RoundTrip(req *http.Request) (*http.Response, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if req.Method != "GET" || req.URL.Host != "api.github.com" || req.URL.Scheme != "https" || req.Header.Get("Authorization") != r.transport.read {
		r.rejected++
		return nil, errScope
	}
	isPage := strings.HasSuffix(req.URL.Path, "/issues") && req.URL.Query().Get("page") == "1"
	if g := r.transport.g; g.Issue != nil {
		root := "/repos/" + g.Scope
		switch req.URL.RequestURI() {
		case root, root + "/git/ref/heads/main":
		case root + "/issues/9":
			r.scopedReads++
			isPage = r.scopedReads > 1 // The first exact read belongs to the probe.
		default:
			r.rejected++
			return nil, errScope
		}
	}
	if isPage {
		r.pages++
		switch r.pages {
		case 2:
			r.transport.title = "Revised acceptance in source"
			r.transport.updated = "2026-01-02T00:00:00Z"
		case 3:
			return &http.Response{StatusCode: 401, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"message":"Grant revoked"}`)), Request: req}, nil
		}
	}
	return r.transport.RoundTrip(req)
}

func TestTrackerBrowserImport(t *testing.T) {
	if os.Getenv("MINKA_TRACKER_BROWSER") != "1" {
		t.Skip("requires the pinned UI and a sandboxed Chrome installation")
	}
	if os.Getenv("CHROMIUM_BIN") == "" {
		t.Fatal("provide the existing Chrome binary")
	}
	t.Run("registered-page", func(t *testing.T) { trackerBrowser(t, false) })
	t.Run("private-issue", func(t *testing.T) { trackerBrowser(t, true) })
}

func trackerBrowser(t *testing.T, single bool) {
	a := setup(t)
	pw := []byte(rand.Text())
	defer clear(pw)
	owner, err := a.s.CreateUser(t.Context(), "reader", pw, true)
	if err != nil {
		t.Fatal(err)
	}
	actor, err := a.s.issue(t.Context(), owner.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	u := client{installation: a, token: actor.token, csrf: actor.CSRF, id: owner.ID, name: "reader"}
	w, p, path := u.project()
	cfg, _, _ := example(t)
	g := trackerGrant{Workspace: w, Project: p, Actor: u.id, Provider: "github", Alias: "test-reader", Scope: cfg.Repository, Resource: "73", Repository: cfg.Repository, Branch: cfg.Branch, Base: cfg.Base, Revision: 1, Read: "reader.ref", ShowTitles: true}
	if single {
		g.Issue = testLimit(time.Now().Unix())
		g.ShowTitles = false
		g.Read = sessionRef
	}
	f := &testTracker{t: t, title: "Readiness for catalog", body: "Excluded provider text", updated: "2026-01-01T00:00:00Z", ready: true}
	var providers Providers = a.mock
	if single {
		u.call(200, api+"/auth/logout", object{})
		if err := a.s.Close(); err != nil {
			t.Fatal(err)
		}
		a.bindings = attachReader(t, registeredReader(t, g), true)
		existing, err := a.bindings.OpenReaderStore(t.Context(), a.root)
		if err != nil {
			t.Fatal(err)
		}
		a.s = existing
		providers = withoutProviders{a.mock}
		f.g, f.read = g, "Bearer github_"+"pat_"+"fixture00"
	} else {
		f.install(a, g)
	}
	r := &browserReader{transport: f}
	a.bindings.transport = r
	cert, err := EphemeralLoopbackTLS()
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	key := sha256.Sum256(leaf.RawSubjectPublicKeyInfo)
	server := httptest.NewUnstartedServer(nil)
	defer server.Close()
	origin := "https://" + server.Listener.Addr().String()
	srv, err := NewWithBindings(a.s, origin, providers, a.bindings)
	if err != nil {
		t.Fatal(err)
	}
	if srv.ui == nil {
		t.Fatal("build the console first")
	}
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			if ref := r.Header.Get("Referer"); r.Header.Get("Origin") != origin || (ref != "" && (!single || ref != origin+"/")) {
				t.Error("POST must send exact Origin and never a page URL")
			}
		}
		srv.ServeHTTP(w, r)
	})
	server.TLS = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS13}
	server.StartTLS()
	ctl, err := json.Marshal(object{"origin": origin, "pin": base64.StdEncoding.EncodeToString(key[:]), "name": u.name, "credential": string(pw), "single": single})
	if err != nil {
		t.Fatal(err)
	}
	defer clear(ctl)
	ctx, cancel := context.WithTimeout(t.Context(), 95*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", filepath.Join("..", "..", "frontend", "scripts", "tracker-browser.mjs"))
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "TMPDIR=" + t.TempDir(), "LANG=C.UTF-8", "CHROMIUM_BIN=" + os.Getenv("CHROMIUM_BIN")}
	cmd.Stdin = bytes.NewReader(ctl)
	// Never print unfiltered browser, HTTP or credential output on failure.
	data, err := cmd.Output()
	var trace struct {
		Step     string
		Ticket   string
		Accepted int
		Conflict int
		Replayed bool
	}
	if json.Unmarshal(data, &trace) != nil || len(trace.Step) > 40 || strings.Trim(trace.Step, "abcdefghijklmnopqrstuvwxyz-") != "" {
		t.Fatal("browser driver could not return a safe trace")
	}
	if err != nil || trace.Step != "complete" || trace.Accepted != 200 || trace.Conflict != 409 || !trace.Replayed {
		t.Fatalf("tracker browser stopped at %q", trace.Step)
	}
	server.Close()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.rejected != 0 || r.pages != 3 || f.writes != 0 || single && r.scopedReads != 4 {
		t.Fatal("unexpected provider traffic")
	}
	if !slug.MatchString(trace.Ticket) {
		t.Fatal("ticket identity")
	}
	var count int
	if err = a.s.db.QueryRow("SELECT count(*) FROM tickets WHERE workspace=? AND project=?", w, p).Scan(&count); err != nil || count != 1 {
		t.Fatal("expected exactly one ticket")
	}
	if single {
		if err := a.bindings.EndReaderStore(a.s); err != nil {
			t.Fatal(err)
		}
		// Inspect the saved rows with a separate synthetic test observer only
		// after the browser listener closes and its session is invalidated.
		observer, err := a.s.issue(t.Context(), owner.ID, "")
		if err != nil {
			t.Fatal(err)
		}
		u.token, u.csrf = observer.token, observer.CSRF
	}
	view := u.call(200, path+"/tickets/"+trace.Ticket, nil)
	if view["tracker_sync"] != "read_import" || view["worker_authorized"] != false || view["ticket"].(object)["run_id"] == nil {
		t.Fatal("missing admission or worker gate")
	}
	// A 401 must hide the source observation without erasing the review.
	if view["repository_verified"] != false || view["tracker_change"] != nil || !hasRefreshBarrier(view) {
		t.Fatal("revoked grant still exposed a source change or lost the barrier")
	}
	if err = a.s.db.QueryRow("SELECT count(*) FROM tracker_changes WHERE workspace=? AND project=? AND ticket=?", w, p, trace.Ticket).Scan(&count); err != nil || count != 1 {
		t.Fatal("expected one durable tracker change")
	}
	if u.call(200, path+"/connection", nil)["status"] != "check_access" {
		t.Fatal("revocation not reflected")
	}
	t.Logf("GitHub in-process transport, TLS browser, one durable admission, replay %d, duplicate %d, changed issue held, revoked, no external writes", trace.Accepted, trace.Conflict)
}
