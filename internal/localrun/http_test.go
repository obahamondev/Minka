package localrun

import (
	"bufio"
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/console"
	"github.com/obahamondev/Minka/internal/domain"
)

func TestLocalBrowserBoundary(t *testing.T) {
	j := openTest(t, testRoot(t))
	e := &engine{j: j, notified: make(chan struct{})}
	leaf, err := console.EphemeralLoopbackTLS()
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(nil)
	first, second := nonce(), nonce()
	wb := newWeb(e, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "shell") }), server.Listener.Addr().String(), first, second)
	server.Config.Handler = wb
	server.TLS = &tls.Config{Certificates: []tls.Certificate{leaf}, MinVersion: tls.VersionTLS13}
	server.StartTLS()
	defer server.Close()
	cert, err := x509.ParseCertificate(leaf.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	tr := &http.Transport{Proxy: nil, TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS13}}
	defer tr.CloseIdleConnections()
	client := http.Client{Transport: tr, Timeout: 8 * time.Second}
	scope := prefix + j.profile.Workspace + "/"
	type principal struct {
		cookie *http.Cookie
		csrf   string
	}
	var none principal
	do := func(p principal, path string, data any, code int, customize func(*http.Request)) (*http.Response, []byte) {
		t.Helper()
		var body []byte
		method := "GET"
		if data != nil {
			method = "POST"
			if raw, ok := data.(string); ok {
				body = []byte(raw)
			} else {
				body, _ = json.Marshal(data)
			}
		}
		req, err := http.NewRequest(method, server.URL+path, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if p.cookie != nil {
			req.AddCookie(p.cookie)
		}
		if method == "POST" {
			req.Header.Set("Origin", server.URL)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Minka-CSRF", p.csrf)
		}
		if customize != nil {
			customize(req)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		dataRead, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != code {
			t.Fatalf("%s %s returned %d, want %d (%v)", method, path, res.StatusCode, code, err)
		}
		if bytes.Contains(dataRead, []byte(first)) || bytes.Contains(dataRead, []byte(second)) {
			t.Fatal("capability leak")
		}
		return res, dataRead
	}
	login := func(token, role string) principal {
		t.Helper()
		add := func(r *http.Request) { r.Header.Set("X-Minka-Launch", token) }
		res, _ := do(none, "/local", nil, 200, add)
		cookies := res.Cookies()
		if len(cookies) != 1 || !cookies[0].HttpOnly || !cookies[0].Secure || cookies[0].SameSite != http.SameSiteStrictMode || cookies[0].Path != "/" {
			t.Fatal("unsafe cookie")
		}
		do(none, "/local", nil, 403, add)
		p := principal{cookie: cookies[0]}
		_, b := do(p, prefix+"session", nil, 200, nil)
		var api struct {
			Session session `json:"session"`
		}
		if json.Unmarshal(b, &api) != nil || api.Session.Role != role || len(api.Session.CSRF) != 48 {
			t.Fatal("unbound role")
		}
		p.csrf = api.Session.CSRF
		return p
	}
	do(none, scope+"snapshot", nil, 401, nil)
	a := login(first, creator)
	b := login(second, reviewer)
	for _, key := range []string{"Origin", "X-Forwarded-For", "X-Real-IP", "Forwarded", "Sec-Fetch-Site", "X-Minka-CSRF", "Host"} {
		do(a, scope+"preview", sample, 403, func(req *http.Request) {
			if key == "Host" {
				req.Host = "different.test"
				return
			}
			req.Header.Set(key, "other")
		})
	}
	do(a, scope+"preview", "{\"Title\":\"a\",\"title\":\"b\"}", 400, nil)
	do(a, scope+"commands", map[string]string{"actor": "reviewer"}, 400, nil)
	do(a, prefix+"foreign/snapshot", nil, 404, nil)
	do(a, "/api/v1/workspaces", nil, 404, nil)
	do(b, scope+"preview", sample, 403, nil)
	testOp := SourceCommand{nonce(), j.profile.Workspace, "synthetic", "github", 0, "connect"}
	do(b, scope+"sources", testOp, 403, nil)
	do(a, scope+"sources", map[string]string{"access_token": "invalid"}, 400, nil)
	do(a, scope+"preview", sample, 200, nil)
	draft := newCommand(t, j.profile, sample)
	do(a, scope+"commands", draft, 200, nil)
	do(a, scope+"deliveries/"+draft.Key, nil, 200, nil)
	do(b, scope+"deliveries/"+draft.Key, nil, 404, nil)
	_, body := do(b, scope+"tickets/LAB-1", nil, 200, nil)
	var entry Entry
	if domain.Strict(body, &entry) != nil || len(entry.Events) != 3 {
		t.Fatal("ticket")
	}
	ref := scope + "artifacts/LAB-1/3/"
	plan := ref + entry.Subject + "/aws-review.json"
	do(none, plan, nil, 401, nil)
	do(b, plan, nil, 403, nil)
	do(a, ref+domain.Hash(nil)+"/aws-review.json", nil, 409, nil)
	handoff := ref + entry.Subject + "/aws-review.zip"
	do(none, handoff, nil, 401, nil)
	do(b, handoff, nil, 403, nil)
	do(a, ref+domain.Hash(nil)+"/aws-review.zip", nil, 409, nil)
	do(a, strings.Replace(handoff, j.profile.Workspace, "other", 1), nil, 404, nil)
	do(a, strings.Replace(plan, j.profile.Workspace, "other", 1), nil, 404, nil)
	do(a, ref+domain.Hash(nil)+"/review.zip", nil, 409, nil)
	res, z := do(b, ref+entry.Subject+"/review.zip", nil, 200, nil)
	if res.Header.Get("X-Minka-SHA256") != domain.Hash(z) || entry.Ticket.Doc.Archive != domain.Hash(z) {
		t.Fatal("download")
	}
	do(a, scope+"commands", cmd(entry.Ticket, "approve"), 403, nil)
	queuedOp := waitCommand(entry.Ticket)
	do(a, scope+"commands", queuedOp, 403, nil)
	do(b, scope+"commands", queuedOp, 409, nil)
	do(b, scope+"commands", queuedOp, 403, func(req *http.Request) { req.Header.Del("X-Minka-CSRF") })
	do(b, scope+"commands", queuedOp, 403, func(req *http.Request) { req.Header.Set("Origin", "https://other.invalid") })
	// A pending start may not outlive the session that approved it.
	key := domain.Hash([]byte(b.cookie.Value))
	wb.mu.Lock()
	saved := wb.sessions[key]
	short := saved
	short.Expires = queuedOp.Expires - 1
	wb.sessions[key] = short
	wb.mu.Unlock()
	do(b, scope+"commands", queuedOp, 403, nil)
	wb.mu.Lock()
	wb.sessions[key] = saved
	wb.mu.Unlock()
	do(a, scope+"events/999", nil, 409, nil)
	req, _ := http.NewRequest("GET", server.URL+scope+"events/0", nil)
	req.AddCookie(b.cookie)
	req.Header.Set("Last-Event-ID", "2")
	rs, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer rs.Body.Close()
	scanner := bufio.NewScanner(rs.Body)
	if !scanner.Scan() || scanner.Text() != "id: 3" {
		t.Fatal("resume", scanner.Err())
	}
	do(b, scope+"logout", "{}", 200, nil)
	for scanner.Scan() {
	}
	if scanner.Err() != nil {
		t.Fatal("stream not revoked", scanner.Err())
	}
	do(b, scope+"commands", cmd(entry.Ticket, "approve"), 401, nil)
	do(b, scope+"commands", queuedOp, 401, nil)
	do(b, plan, nil, 401, nil)
	do(b, scope+"snapshot", nil, 401, nil)
	do(a, scope+"snapshot", nil, 200, nil)
	do(a, scope+"sources", testOp, 200, nil)
	do(a, scope+"source-deliveries/"+testOp.Key, nil, 200, nil)
	do(b, scope+"sources", testOp, 401, nil)
	_, raw := do(a, scope+"snapshot", nil, 200, nil)
	var snap Snapshot
	if domain.Strict(raw, &snap) != nil || len(snap.Sources) != 3 || snap.Sequence != 4 || snap.Sources[0].Origin == nil {
		t.Fatal("missing tracker snapshot")
	}
	src := snap.Sources[0]
	_, raw = do(a, scope+"preview", map[string]any{"title": src.Draft.Title, "path": src.Draft.Path, "status": src.Draft.Status, "origin": src.Origin}, 200, nil)
	var pre Preview
	if domain.Strict(raw, &pre) != nil || pre.Origin == nil || *pre.Origin != *src.Origin {
		t.Fatal("preview lost the binding")
	}
	ticket := fromTicket(t, j, src, Ticket{})
	do(a, scope+"commands", ticket, 200, nil)
	_, raw = do(a, scope+"commands", ticket, 200, nil)
	if !bytes.Contains(raw, []byte(`"replay":true`)) {
		t.Fatal("failed replay")
	}
	ticket.Key = nonce()
	do(a, scope+"commands", ticket, 409, nil)
	testOp.Action = "revoke"
	testOp.Key = nonce()
	testOp.Version = 1
	do(a, scope+"sources", testOp, 200, nil)
	testOp.Action = "refresh"
	testOp.Key = nonce()
	testOp.Version = 2
	do(a, scope+"sources", testOp, 403, nil)
}
func TestProtectedHandoff(t *testing.T) {
	root := testRoot(t)
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "once")
	clean, err := publish(path, []byte("test"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := os.Lstat(path)
	if err != nil || !isPrivate(st, false) {
		t.Fatal("handoff permissions")
	}
	if _, err = publish(path, []byte("new")); err == nil {
		t.Fatal("overwrote launch")
	}
	if err = os.Rename(path, path+".moved"); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, []byte(strings.Repeat("x", 6)), 0600); err != nil {
		t.Fatal(err)
	}
	clean()
	if _, err = os.Stat(path); err != nil {
		t.Fatal("removed unrelated file")
	}
}
