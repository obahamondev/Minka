package loginprovider

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/obahamondev/Minka/internal/domain"
	"golang.org/x/oauth2"
)

// Flow stays on the server. Only URL may be used as a browser redirect.
type Flow struct {
	URL, State, Nonce, Verifier string
}

type Identity struct{ Issuer, Subject string }

// ValidIdentity also checks identities registered by the operator. The issuer
// and subject pair is the only durable mapping. Never link by email or login.
func ValidIdentity(id Identity) bool {
	if !subject.MatchString(id.Subject) || domain.Sensitive([]byte(id.Subject)) {
		return false
	}
	switch id.Issuer {
	case googleIssuer:
		return true
	case githubIssuer:
		n, err := strconv.ParseInt(id.Subject, 10, 64)
		return err == nil && n > 0 && id.Subject == strconv.FormatInt(n, 10)
	default:
		tenant := strings.TrimSuffix(strings.TrimPrefix(id.Issuer, microsoftBase), "/v2.0")
		return validTenant(tenant) && id.Issuer == microsoftBase+tenant+"/v2.0"
	}
}

// ValidForProvider protects the callback boundary when alternative provider
// directories implement the same interface.
func ValidForProvider(name string, id Identity) bool {
	if !ValidIdentity(id) {
		return false
	}
	switch name {
	case "google":
		return id.Issuer == googleIssuer
	case "github":
		return id.Issuer == githubIssuer
	case "microsoft":
		return strings.HasPrefix(id.Issuer, microsoftBase)
	}
	return false
}

// Accepts pins existing links to the active registration, including the
// exact Microsoft tenant after configuration changes or a process restart.
func (d *Directory) Accepts(name string, id Identity) bool {
	return d.AcceptsIssuer(name, id.Issuer) && ValidForProvider(name, id)
}

// AcceptsIssuer binds a supplied authorization response issuer (RFC 9207)
// to the same registration before any authorization code can leave Minka.
func (d *Directory) AcceptsIssuer(name, issuer string) bool {
	return d != nil && d.providers[name] != nil && issuer != "" && d.providers[name].issuer == issuer
}

func (d *Directory) Begin(name string) (Flow, error) { return d.begin(name, false) }

// BeginLink requests explicit account selection in addition to fresh PKCE.
func (d *Directory) BeginLink(name string) (Flow, error) { return d.begin(name, true) }

func (d *Directory) begin(name string, link bool) (Flow, error) {
	if d == nil || d.providers[name] == nil {
		return Flow{}, domain.ErrDenied
	}
	p := d.providers[name]
	f := Flow{State: oauth2.GenerateVerifier(), Verifier: oauth2.GenerateVerifier()}
	opts := []oauth2.AuthCodeOption{oauth2.S256ChallengeOption(f.Verifier)}
	if link {
		opts = append(opts, oauth2.SetAuthURLParam("prompt", "select_account"))
	}
	if p.verifier != nil {
		f.Nonce = oauth2.GenerateVerifier()
		opts = append(opts, oidc.Nonce(f.Nonce))
	}
	f.URL = p.cfg.AuthCodeURL(f.State, opts...)
	return f, nil
}

// Finish must follow atomic consumption of a server-side flow bound to the
// same provider, browser, state and expiry. Never pass verifier or nonce from
// request parameters. Provider responses and credentials never cross this API.
func (d *Directory) Finish(ctx context.Context, name, code, nonce, verifier string) (Identity, error) {
	if d == nil || d.providers[name] == nil || len(code) == 0 || len(code) > 8192 || strings.ContainsAny(code, "\r\n\x00") || !opaque.MatchString(verifier) {
		return Identity{}, domain.ErrDenied
	}
	p := d.providers[name]
	if p.verifier != nil && !opaque.MatchString(nonce) || p.verifier == nil && nonce != "" {
		return Identity{}, domain.ErrDenied
	}
	ctx, cancel := context.WithTimeout(oidc.ClientContext(ctx, d.client), 15*time.Second)
	defer cancel()
	tok, err := p.cfg.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil || !tok.Valid() || !strings.EqualFold(tok.TokenType, "bearer") {
		return Identity{}, domain.ErrDenied
	}
	var id Identity
	if name == "github" {
		id = d.githubIdentity(ctx, tok)
	} else {
		id = p.oidcIdentity(ctx, tok, nonce)
	}
	if !ValidForProvider(name, id) {
		return Identity{}, domain.ErrDenied
	}
	return id, nil
}

func (p *provider) oidcIdentity(ctx context.Context, tok *oauth2.Token, nonce string) Identity {
	raw, ok := tok.Extra("id_token").(string)
	if !ok || len(raw) > 64<<10 {
		return Identity{}
	}
	id, err := p.verifier.Verify(ctx, raw)
	if err != nil || id.Issuer != p.issuer || len(id.Audience) != 1 || id.Audience[0] != p.cfg.ClientID || subtle.ConstantTimeCompare([]byte(id.Nonce), []byte(nonce)) != 1 {
		return Identity{}
	}
	now := time.Now()
	if id.IssuedAt.IsZero() || id.IssuedAt.After(now.Add(time.Minute)) || !id.Expiry.After(now) || !id.Expiry.After(id.IssuedAt) {
		return Identity{}
	}
	var extra struct {
		Party  string `json:"azp"`
		Tenant string `json:"tid"`
	}
	if id.Claims(&extra) != nil || extra.Party != "" && extra.Party != p.cfg.ClientID || p.tenant != "" && p.tenant != extra.Tenant {
		return Identity{}
	}
	if id.AccessTokenHash != "" && id.VerifyAccessToken(tok.AccessToken) != nil {
		return Identity{}
	}
	return Identity{Issuer: p.issuer, Subject: id.Subject}
}

func (d *Directory) githubIdentity(ctx context.Context, tok *oauth2.Token) Identity {
	// GitHub OAuth may return previously approved scopes. Require a dedicated
	// identity-only registration with no additional grants.
	if tok.Extra("scope") != "" {
		return Identity{}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, githubUser, nil)
	if err != nil {
		return Identity{}
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Minka")
	tok.SetAuthHeader(req)
	resp, err := d.client.Do(req)
	if err != nil {
		return Identity{}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("X-OAuth-Scopes") != "" {
		return Identity{}
	}
	var user struct {
		ID int64 `json:"id"`
	}
	if json.NewDecoder(resp.Body).Decode(&user) != nil || user.ID <= 0 {
		return Identity{}
	}
	return Identity{Issuer: githubIssuer, Subject: strconv.FormatInt(user.ID, 10)}
}
