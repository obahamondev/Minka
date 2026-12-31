package loginprovider

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/obahamondev/Minka/internal/domain"
)

// Both the runtime and operator check enforce the same pinned HTTPS endpoints.
func discover(ctx context.Context, p *provider) (*oidc.Provider, error) {
	meta, err := oidc.NewProvider(ctx, p.issuer)
	if err != nil {
		return nil, domain.ErrDenied
	}
	var cfg oidc.ProviderConfig
	if meta.Claims(&cfg) != nil || !trustedMetadata(p, cfg) {
		return nil, domain.ErrDenied
	}
	return meta, nil
}

type PublicDiscovery struct {
	Document       string `json:"document_sha256"`
	S256Advertised bool   `json:"s256_advertised"`
}

// CheckDiscovery accepts no URLs, registration files or credentials. The
// document alone cannot attest to a client, a login or actual PKCE enforcement.
func CheckDiscovery(ctx context.Context, name, tenant string) (PublicDiscovery, error) {
	tr := providerTransport()
	// Public metadata follows the host's managed HTTPS route, just like
	// anonymous repository reads. Never install this on the login client:
	// exchanging a code or client secret requires its own trusted path.
	tr.Proxy = http.ProxyFromEnvironment
	defer tr.CloseIdleConnections()
	return checkDiscovery(ctx, name, tenant, tr)
}
func checkDiscovery(ctx context.Context, name, tenant string, tr http.RoundTripper) (PublicDiscovery, error) {
	p := &provider{tenant: tenant}
	switch {
	case name == "google" && tenant == "":
		p.issuer = googleIssuer
	case name == "microsoft" && validTenant(tenant):
		p.issuer = microsoftBase + tenant + "/v2.0"
	default:
		return PublicDiscovery{}, domain.ErrInvalid
	}
	d, err := open(ctx, "", "", tr)
	if err != nil {
		return PublicDiscovery{}, err
	}
	meta, err := discover(oidc.ClientContext(ctx, d.client), p)
	if err != nil {
		return PublicDiscovery{}, err
	}
	var raw json.RawMessage
	var doc struct {
		Challenges []string `json:"code_challenge_methods_supported"`
		Responses  []string `json:"response_types_supported"`
		Scopes     []string `json:"scopes_supported"`
	}
	if meta.Claims(&raw) != nil || meta.Claims(&doc) != nil || !slices.Contains(doc.Responses, "code") || !slices.Contains(doc.Scopes, oidc.ScopeOpenID) || doc.Challenges != nil && !slices.Contains(doc.Challenges, "S256") {
		return PublicDiscovery{}, domain.ErrDenied
	}
	return PublicDiscovery{domain.Hash(raw), slices.Contains(doc.Challenges, "S256")}, nil
}
