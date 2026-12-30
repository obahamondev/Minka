package main

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/console"
)

// Test the actual hosted listener on a private loopback address, with one
// canonical DNS name. Only this disposable Go client trusts the test leaf.
// No browser trust change, account, tracker, provider exchange or tunnel.
func TestHostedGitHubLoopbackDenial(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil || os.Chmod(dir, 0700) != nil {
		t.Fatal("test directory")
	}
	state := filepath.Join(dir, "control")
	store, err := console.Open(t.Context(), state)
	if err != nil {
		t.Fatal(err)
	}
	pair, cert, err := store.LoopbackTLS()
	if store.Close() != nil || err != nil {
		t.Fatal("test TLS")
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil || leaf.VerifyHostname("localhost") != nil {
		t.Fatal("test leaf")
	}
	roots := x509.NewCertPool()
	roots.AddCert(leaf)
	reg, ref := filepath.Join(dir, "login.json"), filepath.Join(dir, "test-only.ref")
	b, err := json.Marshal(map[string]map[string]string{"github": {"client_id": "synthetic-only", "client_secret_file": ref}})
	if err != nil || os.WriteFile(ref, []byte(rand.Text()), 0600) != nil || os.WriteFile(reg, b, 0600) != nil {
		t.Fatal("test registration")
	}
	s, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := s.Addr().String()
	_, port, _ := net.SplitHostPort(addr)
	host := "localhost:" + port
	origin := "https://" + host
	ctx, stop := context.WithTimeout(t.Context(), 15*time.Second)
	defer stop()
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	var serverErr error
	go func() {
		defer close(done)
		serverErr = serveConsole(ctx, []string{"-mode", "hosted", "-listen", addr, "-origin", origin, "-state", state,
			"-tls-cert", cert, "-tls-key", filepath.Join(state, "loopback.key"), "-login-providers", reg})
	}()
	defer func() {
		stop()
		<-done
		if serverErr != nil {
			t.Error(serverErr)
		}
	}()
	tr := &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS13},
		DialContext: func(ctx context.Context, network, target string) (net.Conn, error) {
			if target != host {
				return nil, http.ErrNotSupported
			}
			return (&net.Dialer{}).DialContext(ctx, network, addr)
		},
	}
	defer tr.CloseIdleConnections()
	c := http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	// Wait only for the test listener, never retry a POST.
	for {
		conn, err := net.DialTimeout("tcp", addr, 100*time.Millisecond)
		if err == nil {
			conn.Close()
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("startup timeout")
		case <-done:
			t.Fatal("early stop")
		case <-time.After(15 * time.Millisecond):
		}
	}
	send := func(method, path, from, authority string, flow *http.Cookie, status int) ([]byte, []*http.Cookie) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, origin+path, nil)
		if err != nil {
			t.Fatal("test request")
		}
		req.Host = authority
		if method == "POST" {
			req.Body = io.NopCloser(strings.NewReader("{}"))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Origin", from)
		}
		if flow != nil {
			req.AddCookie(flow)
		}
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal("local TLS request")
		}
		defer resp.Body.Close()
		if resp.StatusCode != status || resp.TLS.Version != tls.VersionTLS13 || !resp.TLS.PeerCertificates[0].Equal(leaf) ||
			resp.Header.Get("Cache-Control") != "no-store" || resp.Header.Get("Referrer-Policy") != "no-referrer" {
			t.Fatalf("unexpected local response %d, wanted %d", resp.StatusCode, status)
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 8192))
		if err != nil {
			t.Fatal("response read")
		}
		return body, resp.Cookies()
	}
	const auth = "/api/v1/auth/github/"
	send("POST", auth+"start", "null", host, nil, 403)
	send("POST", auth+"start", "https://"+addr, host, nil, 403)
	send("POST", auth+"start", origin, addr, nil, 403)
	body, cookies := send("POST", auth+"start", origin, host, nil, 200)
	var next struct {
		URL string `json:"authorization_url"`
	}
	if json.Unmarshal(body, &next) != nil || len(cookies) != 1 {
		t.Fatal("missing challenge")
	}
	flow := cookies[0]
	if !flow.Secure || !flow.HttpOnly || flow.SameSite != http.SameSiteLaxMode || flow.Domain != "" {
		t.Fatal("challenge policy")
	}
	u, err := url.Parse(next.URL)
	if err != nil || u.Scheme != "https" || u.Host != "github.com" || u.Path != "/login/oauth/authorize" {
		t.Fatal("authorization origin")
	}
	q := u.Query()
	if q.Get("redirect_uri") != origin+auth+"callback" || q.Has("scope") || q.Get("state") == "" ||
		q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" {
		t.Fatal("redirect contract")
	}
	// An explicit refusal must consume the challenge once. Neither request
	// supplies an authorization code, so this cannot trigger a token exchange.
	path := auth + "callback?error=access_denied&state=" + url.QueryEscape(q.Get("state"))
	_, cleared := send("GET", path, "", host, flow, 401)
	_, replayed := send("GET", path, "", host, flow, 401)
	if len(cleared) != 1 || cleared[0].Name != flow.Name || cleared[0].Value != "" || len(replayed) != 0 {
		t.Fatal("refusal did not consume exactly one challenge")
	}
	send("GET", "/api/v1/session", "", host, nil, 401)
}
