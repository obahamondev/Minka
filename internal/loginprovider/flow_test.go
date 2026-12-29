package loginprovider

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/obahamondev/Minka/internal/domain"
	"golang.org/x/oauth2"
)

const (
	site = "https://console.example.invalid"
	tid  = "9a36a40d-6f83-42e6-9899-454d933d6210"
	ms   = microsoftBase + tid
)

type transport func(*http.Request) (*http.Response, error)

func (tr transport) RoundTrip(r *http.Request) (*http.Response, error) { return tr(r) }

func reply(v any) (*http.Response, error) {
	b, err := json.Marshal(v)
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(b))}, err
}

func config(t *testing.T, name string) string {
	t.Helper()
	root := t.TempDir()
	secret := filepath.Join(root, "credential")
	if err := os.WriteFile(secret, []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(root, "identity.json")
	cfg := registration{ClientID: "login-app", SecretFile: secret}
	if name == "microsoft" {
		cfg.Tenant = tid
	}
	data, err := json.Marshal(map[string]registration{name: cfg})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(p, data, 0600); err != nil {
		t.Fatal(err)
	}
	return p
}

func checkBegin(t *testing.T, d *Directory, name string) Flow {
	t.Helper()
	f, err := d.Begin(name)
	if err != nil {
		t.Fatal(err)
	}
	second, err := d.BeginLink(name)
	linkURL, parseErr := url.Parse(second.URL)
	if parseErr != nil || linkURL.Query().Get("prompt") != "select_account" || linkURL.Query().Get("code_challenge") != oauth2.S256ChallengeFromVerifier(second.Verifier) {
		t.Fatal("fresh account selection and PKCE required")
	}
	if err != nil || f.State == second.State || f.Verifier == second.Verifier || f.State == f.Verifier || name != "github" && (f.Nonce == second.Nonce || f.State == f.Nonce) {
		t.Fatal("missing flow entropy")
	}
	u, err := url.Parse(f.URL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") != oauth2.S256ChallengeFromVerifier(f.Verifier) || q.Get("state") != f.State || q.Get("redirect_uri") != site+"/api/v1/auth/"+name+"/callback" || q.Get("client_id") != "login-app" || q.Get("response_type") != "code" || strings.Contains(f.URL, f.Verifier) || strings.Contains(f.URL, "synthetic") {
		t.Fatal("invalid authorization request")
	}
	if name == "github" {
		if q.Has("scope") || q.Has("nonce") || f.Nonce != "" || u.Host != "github.com" {
			t.Fatal("unexpected GitHub scopes or nonce")
		}
	} else if q.Get("scope") != "openid" || q.Get("nonce") != f.Nonce || f.Nonce == "" {
		t.Fatal("missing OIDC binding")
	}
	return f
}

func checkExchange(r *http.Request, name, verifier string) bool {
	if r.Method != "POST" || r.ParseForm() != nil {
		return false
	}
	v := r.PostForm
	return v.Get("code") == "one-use" && v.Get("code_verifier") == verifier && v.Get("client_secret") == "synthetic" && v.Get("client_id") == "login-app" && v.Get("grant_type") == "authorization_code" && v.Get("redirect_uri") == site+"/api/v1/auth/"+name+"/callback"
}

func TestOIDCIdentity(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"google", "microsoft"} {
		t.Run(name, func(t *testing.T) {
			issuer, auth, token, keys := googleIssuer, googleIssuer+"/o/oauth2/v2/auth", "https://oauth2.googleapis.com/token", "https://www.googleapis.com/oauth2/v3/certs"
			if name == "microsoft" {
				issuer, auth, token, keys = ms+"/v2.0", ms+"/oauth2/v2.0/authorize", ms+"/oauth2/v2.0/token", ms+"/discovery/v2.0/keys"
			}
			meta := map[string]any{"issuer": issuer, "authorization_endpoint": auth, "token_endpoint": token, "jwks_uri": keys, "id_token_signing_alg_values_supported": []string{"RS256"}}
			var f Flow
			var signed string
			tr := transport(func(r *http.Request) (*http.Response, error) {
				switch r.URL.String() {
				case issuer + "/.well-known/openid-configuration":
					return reply(meta)
				case keys:
					return reply(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, Algorithm: "RS256", Use: "sig"}}})
				case token:
					if !checkExchange(r, name, f.Verifier) {
						return nil, domain.ErrInvalid
					}
					return reply(map[string]string{"access_token": "synthetic", "id_token": signed, "token_type": "Bearer"})
				}
				return nil, domain.ErrDenied
			})
			path := config(t, name)
			d, err := open(t.Context(), path, site, tr)
			if err != nil {
				t.Fatal(err)
			}
			tests := []struct {
				key   string
				value any
			}{
				{"", nil}, {"nonce", "different"}, {"iss", issuer + "/elsewhere"}, {"aud", "other"}, {"azp", "other"}, {"exp", time.Now().Add(-time.Hour).Unix()}, {"sub", ""}, {"signature", nil},
			}
			if name == "microsoft" {
				tests = append(tests, struct {
					key   string
					value any
				}{"tid", "another-tenant"})
			}
			for _, tc := range tests {
				f = checkBegin(t, d, name)
				now := time.Now()
				claims := map[string]any{"iss": issuer, "sub": "principal_42", "aud": "login-app", "iat": now.Unix(), "exp": now.Add(time.Minute).Unix(), "nonce": f.Nonce}
				if name == "microsoft" {
					claims["tid"] = tid
				}
				if tc.key != "" {
					claims[tc.key] = tc.value
				}
				raw, err := json.Marshal(claims)
				if err != nil {
					t.Fatal(err)
				}
				jwt, err := signer.Sign(raw)
				if err != nil {
					t.Fatal(err)
				}
				signed, err = jwt.CompactSerialize()
				if err != nil {
					t.Fatal(err)
				}
				if tc.key == "signature" {
					signed = signed[:strings.LastIndexByte(signed, '.')+1] + "YQ"
				}
				got, err := d.Finish(t.Context(), name, "one-use", f.Nonce, f.Verifier)
				if tc.key == "" {
					if err != nil || got != (Identity{issuer, "principal_42"}) {
						t.Fatalf("valid identity rejected: %v", err)
					}
				} else if err != domain.ErrDenied || got != (Identity{}) {
					t.Fatalf("%s should fail closed", tc.key)
				}
			}
			meta["token_endpoint"] = "https://other.invalid/exchange"
			if _, err := open(t.Context(), path, site, tr); err != domain.ErrDenied {
				t.Fatal("accepted substituted discovery endpoint")
			}
		})
	}
}

func TestGitHubIdentityOnly(t *testing.T) {
	var f Flow
	calls := 0
	mode := ""
	tr := transport(func(r *http.Request) (*http.Response, error) {
		calls++
		switch r.URL.String() {
		case "https://github.com/login/oauth/access_token":
			if !checkExchange(r, "github", f.Verifier) {
				return nil, domain.ErrInvalid
			}
			switch mode {
			case "redirect":
				return &http.Response{StatusCode: 307, Header: http.Header{"Location": {"https://untrusted.invalid/other"}}, Body: http.NoBody}, nil
			case "error":
				return reply(map[string]string{"error": "synthetic"})
			case "scope":
				return reply(map[string]string{"access_token": "synthetic", "scope": "repo", "token_type": "bearer"})
			}
			return reply(map[string]string{"access_token": "synthetic", "scope": "", "token_type": "bearer"})
		case githubUser:
			if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer synthetic" {
				return nil, domain.ErrInvalid
			}
			resp, err := reply(map[string]any{"id": 42, "login": "mutable", "email": "not-an-identifier@example.invalid"})
			if mode == "header" {
				resp.Header.Set("X-OAuth-Scopes", "repo")
			}
			return resp, err
		}
		t.Errorf("request outside GitHub login")
		return nil, domain.ErrDenied
	})
	d, err := open(t.Context(), config(t, "github"), site, tr)
	if err != nil || !slices.Equal(d.Names(), []string{"github"}) {
		t.Fatal("GitHub not configured")
	}
	for _, test := range []string{"", "scope", "header", "redirect", "error"} {
		calls, mode = 0, test
		f = checkBegin(t, d, "github")
		got, err := d.Finish(t.Context(), "github", "one-use", f.Nonce, f.Verifier)
		if test == "" {
			if err != nil || got != (Identity{githubIssuer, "42"}) || calls != 2 {
				t.Fatalf("expected subject ID: %v", err)
			}
		} else if err != domain.ErrDenied || got != (Identity{}) || (test != "header" && calls != 1) {
			t.Fatalf("unexpected response for %s", test)
		}
	}
}

func TestLinkTracksRegisteredTenant(t *testing.T) {
	reg := microsoftBase + tid + "/v2.0"
	d := Directory{providers: map[string]*provider{"microsoft": {issuer: reg}}}
	other := microsoftBase + "b499cfe6-356a-4160-9eb3-3f2ada401775/v2.0"
	if !d.AcceptsIssuer("microsoft", reg) || d.AcceptsIssuer("microsoft", other) || d.AcceptsIssuer("github", githubIssuer) {
		t.Fatal("authorization issuer bypassed registration")
	}
	if !d.Accepts("microsoft", Identity{reg, "user"}) || d.Accepts("microsoft", Identity{other, "user"}) || d.Accepts("github", Identity{githubIssuer, "99"}) {
		t.Fatal("stale or disabled registration")
	}
}

func TestProviderMixUp(t *testing.T) {
	identities := map[string]Identity{"github": {githubIssuer, "77"}, "google": {googleIssuer, "77"}, "microsoft": {microsoftBase + tid + "/v2.0", "77"}}
	for name := range identities {
		for provider, id := range identities {
			if ValidForProvider(name, id) != (name == provider) {
				t.Fatal("provider mismatch", name, provider)
			}
		}
	}
}
func TestRegistrationBoundary(t *testing.T) {
	d, err := Open(context.Background(), "", "")
	if err != nil || len(d.Names()) != 0 {
		t.Fatal("empty directory should need no credentials")
	}
	if _, err := d.Begin("github"); err == nil {
		t.Fatal("login enabled without configuration")
	}
	path := config(t, "github")
	for _, origin := range []string{"http://localhost", "https://user@site", "https://site/path", "https://example.invalid?other", "https://site:0", "https://site#suffix"} {
		if _, err := Open(t.Context(), path, origin); err == nil {
			t.Fatal("accepted invalid origin")
		}
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(t.Context(), path, site); err == nil {
		t.Fatal("accepted exposed registration")
	}
	path = config(t, "github")
	other := filepath.Join(filepath.Dir(path), "symlink")
	if err := os.Symlink(path, other); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(t.Context(), other, site); err == nil {
		t.Fatal("accepted symlink")
	}
	for _, id := range []Identity{{githubIssuer, "login"}, {githubIssuer, "010"}, {googleIssuer, "name@example.invalid"}, {microsoftBase + "common/v2.0", "123"}, {"https://github.com.evil.invalid", "1"}} {
		if ValidIdentity(id) {
			t.Fatal("accepted invalid identity")
		}
	}
}
