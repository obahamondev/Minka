package loginprovider

import (
	"net/http"
	"testing"

	"github.com/obahamondev/Minka/internal/domain"
)

func TestCheckDiscoveryPinnedAndUncredentialed(t *testing.T) {
	calls := 0
	doc := map[string]any{
		"issuer": ms + "/v2.0", "authorization_endpoint": ms + "/oauth2/v2.0/authorize", "token_endpoint": ms + "/oauth2/v2.0/token",
		"jwks_uri": ms + "/discovery/v2.0/keys", "id_token_signing_alg_values_supported": []string{"RS256"},
		"response_types_supported": []string{"code"}, "scopes_supported": []string{"openid"},
	}
	tr := transport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "GET" || r.URL.String() != ms+"/v2.0/.well-known/openid-configuration" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Fatal("unexpected discovery request")
		}
		return reply(doc)
	})
	for _, v := range [][2]string{{"google", tid}, {"github", ""}, {"example.invalid", ""}, {"microsoft", "common"}, {"microsoft", tid + "?extra"}} {
		if _, e := checkDiscovery(t.Context(), v[0], v[1], tr); e == nil || calls != 0 {
			t.Fatal("accepted arbitrary authority")
		}
	}
	check := func() (PublicDiscovery, error) { return checkDiscovery(t.Context(), "microsoft", tid, tr) }
	if v, e := check(); e != nil || v.S256Advertised || !domain.Digest(v.Document) {
		t.Fatal("unknown PKCE claims", e)
	}
	doc["code_challenge_methods_supported"] = []string{"plain"}
	if _, e := check(); e == nil {
		t.Fatal("incompatible metadata")
	}
	doc["code_challenge_methods_supported"] = []string{"S256"}
	if v, e := check(); e != nil || !v.S256Advertised {
		t.Fatal("PKCE not observed")
	}
	doc["token_endpoint"] = ms + "/other"
	if _, e := check(); e == nil {
		t.Fatal("untrusted endpoint")
	}
}
