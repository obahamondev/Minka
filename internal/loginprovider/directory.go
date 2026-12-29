// Package loginprovider verifies interactive identities. It never creates
// members, issues Minka sessions or hands a provider token to a tracker.
package loginprovider

import (
	"bytes"
	"context"
	"crypto/tls"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/obahamondev/Minka/internal/domain"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/github"
)

const (
	googleIssuer  = "https://accounts.google.com"
	microsoftBase = "https://login.microsoftonline.com/"
	githubIssuer  = "https://github.com"
	githubUser    = "https://api.github.com/user"
)

var (
	tenantID = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")
	subject  = regexp.MustCompile("^[A-Za-z0-9._~+/=-]{1,255}$")
	clientID = regexp.MustCompile("^[A-Za-z0-9._-]{1,256}$")
	opaque   = regexp.MustCompile("^[A-Za-z0-9_-]{43}$")
)

type registration struct {
	ClientID   string `json:"client_id"`
	SecretFile string `json:"client_secret_file"`
	Tenant     string `json:"tenant_id,omitempty"`
}

type provider struct {
	cfg            oauth2.Config
	issuer, tenant string
	verifier       *oidc.IDTokenVerifier
}

type Directory struct {
	providers map[string]*provider
	client    *http.Client
}

func privateFile(path string) ([]byte, error) {
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil || !filepath.IsAbs(path) || path != canonical || path != filepath.Clean(path) {
		return nil, domain.ErrDenied
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, domain.ErrDenied
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Mode() != 0600 || info.Sys().(*syscall.Stat_t).Nlink != 1 || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return nil, domain.ErrDenied
	}
	data, err := io.ReadAll(io.LimitReader(f, 16385))
	if err != nil || len(data) == 0 || len(data) > 16384 {
		return nil, domain.ErrInvalid
	}
	return data, nil
}

// Only trusted operator configuration picks the origin, never browser headers.
func validOrigin(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || origin != "https://"+u.Host || strings.HasSuffix(u.Host, ":") {
		return false
	}
	if p := u.Port(); p != "" {
		port, e := strconv.ParseUint(p, 10, 16)
		if e != nil || port == 0 {
			return false
		}
	}
	return true
}

// Open discovers only configured providers. Empty path disables external
// login entirely, including network access. There are no default clients.
func Open(ctx context.Context, path, origin string) (*Directory, error) {
	tr := &http.Transport{
		TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout:    5 * time.Second,
		IdleConnTimeout:        60 * time.Second,
		MaxResponseHeaderBytes: 32 << 10,
		MaxConnsPerHost:        8,
	}
	return open(ctx, path, origin, tr)
}

func open(ctx context.Context, path, origin string, tr http.RoundTripper) (*Directory, error) {
	d := &Directory{providers: make(map[string]*provider), client: &http.Client{
		Transport: bounded{tr}, Timeout: 10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return domain.ErrDenied },
	}}
	if path == "" {
		return d, nil
	}
	data, err := privateFile(path)
	if err != nil {
		return nil, err
	}
	var registrations map[string]registration
	if !validOrigin(origin) || domain.Strict(data, &registrations) != nil || len(registrations) == 0 || len(registrations) > 3 {
		return nil, domain.ErrInvalid
	}
	// Reject invalid registrations before discovery or any token exchange.
	for name, r := range registrations {
		if !clientID.MatchString(r.ClientID) || name != "microsoft" && r.Tenant != "" {
			return nil, domain.ErrInvalid
		}
		p := &provider{tenant: r.Tenant}
		switch name {
		case "github":
			p.issuer = githubIssuer
			p.cfg.Endpoint = github.Endpoint
		case "google":
			p.issuer = googleIssuer
		case "microsoft":
			if !validTenant(r.Tenant) {
				return nil, domain.ErrInvalid
			}
			p.issuer = microsoftBase + r.Tenant + "/v2.0"
		default:
			return nil, domain.ErrInvalid
		}
		secret, err := privateFile(r.SecretFile)
		if err != nil {
			return nil, err
		}
		s := strings.TrimSuffix(strings.TrimSuffix(string(secret), "\n"), "\r")
		clear(secret)
		if len(s) == 0 || len(s) > 4096 || strings.IndexFunc(s, func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
			return nil, domain.ErrInvalid
		}
		p.cfg.ClientID = r.ClientID
		p.cfg.ClientSecret = s
		p.cfg.RedirectURL = origin + "/api/v1/auth/" + name + "/callback"
		d.providers[name] = p
	}
	ctx = oidc.ClientContext(ctx, d.client)
	for name, p := range d.providers {
		if name != "github" {
			meta, err := oidc.NewProvider(ctx, p.issuer)
			if err != nil {
				return nil, domain.ErrDenied
			}
			var cfg oidc.ProviderConfig
			if meta.Claims(&cfg) != nil || !trustedMetadata(p, cfg) {
				return nil, domain.ErrDenied
			}
			p.cfg.Endpoint = meta.Endpoint()
			p.cfg.Scopes = []string{oidc.ScopeOpenID}
			p.verifier = meta.Verifier(&oidc.Config{ClientID: p.cfg.ClientID, SupportedSigningAlgs: []string{oidc.RS256}})
		}
		// Avoid retrying a one-use code with a second auth style.
		p.cfg.Endpoint.AuthStyle = oauth2.AuthStyleInParams
	}
	return d, nil
}

func validTenant(id string) bool {
	return tenantID.MatchString(id) && id != "00000000-0000-0000-0000-000000000000"
}

func trustedMetadata(p *provider, m oidc.ProviderConfig) bool {
	if m.IssuerURL != p.issuer || !slices.Contains(m.Algorithms, oidc.RS256) {
		return false
	}
	if p.issuer == googleIssuer {
		return m.AuthURL == googleIssuer+"/o/oauth2/v2/auth" && m.TokenURL == "https://oauth2.googleapis.com/token" && m.JWKSURL == "https://www.googleapis.com/oauth2/v3/certs"
	}
	base := microsoftBase + p.tenant
	return m.AuthURL == base+"/oauth2/v2.0/authorize" && m.TokenURL == base+"/oauth2/v2.0/token" && (m.JWKSURL == base+"/discovery/v2.0/keys" || m.JWKSURL == microsoftBase+"common/discovery/v2.0/keys")
}

// Discovery, key rotation and token responses are all size bounded. Never
// pass upstream error bodies through the public login API.
type bounded struct{ next http.RoundTripper }

func (b bounded) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme != "https" || r.URL.User != nil {
		return nil, domain.ErrDenied
	}
	resp, err := b.next.RoundTrip(r)
	if err != nil {
		return nil, domain.ErrDenied
	}
	defer resp.Body.Close()
	const maxSize = 1 << 20
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxSize+1))
	if err != nil || len(raw) > maxSize {
		return nil, domain.ErrDenied
	}
	resp.Body = io.NopCloser(bytes.NewReader(raw))
	return resp, nil
}

func (d *Directory) Names() []string {
	names := []string{}
	if d != nil {
		for name := range d.providers {
			names = append(names, name)
		}
		slices.Sort(names)
	}
	return names
}
