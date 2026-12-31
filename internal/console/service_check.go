package console

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/obahamondev/Minka"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/loginprovider"
	"github.com/obahamondev/Minka/internal/workflow"
)

type ServiceEvidence struct {
	Schema       string   `json:"schema"`
	Verifier     string   `json:"verifier_sha"`
	Origin       string   `json:"origin_digest"`
	At           string   `json:"observed_utc"`
	TLS          string   `json:"tls"`
	Leaf         string   `json:"leaf_digest"`
	Expires      string   `json:"leaf_expires_utc"`
	Build        string   `json:"ui_commit"`
	Index        string   `json:"index_digest"`
	Workflow     string   `json:"workflow_digest"`
	Execution    string   `json:"execution"`
	Session      int      `json:"anonymous_session"`
	Login        []string `json:"authentication_configured"`
	Writes       bool     `json:"tracker_writes_configured"`
	Reader       bool     `json:"private_reader,omitempty"`
	Requests     int      `json:"requests"`
	RemoteBinary bool     `json:"remote_executable_verified"`
	Release      bool     `json:"release_authorized"`
}

// CheckService reads the public surface of one explicitly selected intake
// console. It never follows a redirect, accepts a cookie or uses a client
// secret. Deployment identity still requires an independent release receipt.
func CheckService(ctx context.Context, origin, sha string, local *x509.Certificate) (ServiceEvidence, error) {
	var empty ServiceEvidence
	if _, e := loginprovider.Inspect("", origin); e != nil || !domain.SHA(sha) {
		return empty, domain.ErrInvalid
	}
	u, e := url.Parse(origin)
	if e != nil || strings.ToLower(u.Hostname()) != u.Hostname() {
		return empty, domain.ErrInvalid
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS13}
	if local != nil {
		if u.Hostname() != "127.0.0.1" || local.IsCA || local.VerifyHostname(u.Hostname()) != nil {
			return empty, domain.ErrDenied
		}
		cfg.RootCAs = x509.NewCertPool()
		cfg.RootCAs.AddCert(local)
	}
	ui := loadFrontend()
	if ui == nil {
		return empty, errors.New("missing reviewed UI")
	}
	latest, e := fs.ReadFile(ui.files, "_minka/builds/latest.json")
	var build struct {
		ID        string `json:"id"`
		Timestamp int64  `json:"timestamp"`
	}
	if e != nil || domain.Strict(latest, &build) != nil || build.ID != sha || build.Timestamp <= 0 {
		return empty, errors.New("local UI revision mismatch")
	}
	graph, e := workflow.Parse(minka.PreviewWorkflow())
	if e != nil || graph.Mode != "preview" || graph.Validate() != nil {
		return empty, domain.ErrDenied
	}

	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	transport := &http.Transport{TLSClientConfig: cfg, MaxResponseHeaderBytes: 32 << 10, DisableCompression: true, TLSHandshakeTimeout: 5 * time.Second}
	defer transport.CloseIdleConnections()
	client := http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	report := ServiceEvidence{Schema: "minka.intake.smoke.v1", Verifier: sha, Origin: domain.Hash([]byte(origin)), TLS: "1.3"}
	// The fixed paths are the entire probe. Refuse cacheable or private
	// replies and never echo a body, a failing URL or a remote diagnostic.
	get := func(path string, status int, verify func([]byte) bool) error {
		req, e := http.NewRequestWithContext(ctx, http.MethodGet, origin+path, nil)
		if e != nil {
			return domain.ErrInvalid
		}
		req.Header.Set("Cache-Control", "no-cache")
		typ := "application/json"
		if path == "/" {
			typ = "text/html"
		}
		req.Header.Set("Accept", typ)
		res, e := client.Do(req)
		if e != nil {
			return errors.New("service transport or TLS verification failed")
		}
		defer res.Body.Close()
		if res.TLS == nil || len(res.TLS.VerifiedChains) == 0 || res.TLS.Version != tls.VersionTLS13 {
			return domain.ErrDenied
		}
		leaf := res.TLS.PeerCertificates[0]
		digest := domain.Hash(leaf.Raw)
		if local != nil && !local.Equal(leaf) || report.Leaf != "" && report.Leaf != digest {
			return errors.New("unexpected service certificate")
		}
		report.Leaf = digest
		report.Expires = leaf.NotAfter.UTC().Format(time.RFC3339)
		if res.StatusCode != status || res.Header.Get("Cache-Control") != "no-store" || len(res.Header.Values("Set-Cookie")) != 0 ||
			!strings.EqualFold(strings.TrimSpace(strings.SplitN(res.Header.Get("Content-Type"), ";", 2)[0]), typ) ||
			res.Header.Get("X-Content-Type-Options") != "nosniff" || path == "/" && res.Header.Get("Content-Security-Policy") != ui.csp {
			return errors.New("unexpected status or policy at " + path)
		}
		limit := int64(64 << 10)
		if path == "/" {
			limit = int64(len(ui.html))
		}
		b, e := io.ReadAll(io.LimitReader(res.Body, limit+1))
		if e != nil || int64(len(b)) > limit || !verify(b) {
			return errors.New("service response mismatch at " + path)
		}
		report.Requests++
		return nil
	}
	if e = get("/healthz", 200, func(data []byte) bool {
		var h struct {
			Status string `json:"status"`
		}
		return domain.Strict(data, &h) == nil && h.Status == "ok"
	}); e != nil {
		return empty, e
	}
	if e = get("/readyz", 200, func(data []byte) bool {
		var r struct {
			Control   bool   `json:"control_plane"`
			Worker    *bool  `json:"worker"`
			UI        bool   `json:"ui"`
			Execution string `json:"execution"`
		}
		if domain.Strict(data, &r) != nil || !r.Control || !r.UI || r.Worker == nil || *r.Worker || r.Execution != "intake_only" {
			return false
		}
		report.Execution = r.Execution
		return true
	}); e != nil {
		return empty, e
	}
	if e = get(api+"/capabilities", 200, func(data []byte) bool {
		var v struct {
			API        string   `json:"api"`
			Auth       []string `json:"authentication"`
			UI         bool     `json:"ui"`
			Worker     *bool    `json:"worker"`
			Writes     *bool    `json:"tracker_writes"`
			Reader     bool     `json:"private_reader"`
			Workflow   string   `json:"workflow"`
			Digest     string   `json:"workflow_digest"`
			Production *bool    `json:"production"`
		}
		if domain.Strict(data, &v) != nil || v.API != api || !v.UI || v.Worker == nil || *v.Worker || v.Writes == nil || v.Production == nil || *v.Production || v.Workflow != graph.ID || v.Digest != graph.Hash() || !slices.Contains(v.Auth, "password") {
			return false
		}
		for i, name := range v.Auth {
			if slices.Contains(v.Auth[:i], name) {
				return false
			}
			switch name {
			case "password", "google", "github", "microsoft":
			default:
				return false
			}
		}
		if v.Reader && (local == nil || *v.Writes || !slices.Equal(v.Auth, []string{"password"})) {
			return false
		}
		report.Login, report.Writes, report.Workflow, report.Reader = v.Auth, *v.Writes, v.Digest, v.Reader
		return true
	}); e != nil {
		return empty, e
	}
	if e = get(api+"/session", 401, func(data []byte) bool {
		var result struct {
			Code    string `json:"code"`
			Message string `json:"message"`
			ID      string `json:"request_id"`
		}
		return domain.Strict(data, &result) == nil && result.Code == "authentication_required" && result.ID != ""
	}); e != nil {
		return empty, e
	}
	report.Session = 401
	if e = get("/_minka/builds/latest.json", 200, func(data []byte) bool { return bytes.Equal(data, latest) }); e != nil {
		return empty, e
	}
	if e = get("/", 200, func(data []byte) bool { return bytes.Equal(data, ui.html) }); e != nil {
		return empty, e
	}
	report.Index, report.Build = domain.Hash(ui.html), build.ID
	report.At = time.Now().UTC().Format(time.RFC3339)
	return report, nil
}
