package tracker

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/obahamondev/Minka/internal/domain"
)

func TestPublicTargetCannotAuthorizePrivateProbe(t *testing.T) {
	c := github()
	c.Credentials = nil
	c.PublicRead = true
	calls := 0
	sha := strings.Repeat("a", 40)
	private := false
	c.Transport = transport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "GET" || r.URL.Host != "api.github.com" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Fatal("nonpublic request")
		}
		switch r.URL.RequestURI() {
		case "/repos/demo/service":
			doc, _ := json.Marshal(object{"full_name": "demo/service", "id": 17, "has_issues": true, "private": private})
			return reply(200, string(doc)), nil
		case "/repos/demo/service/issues?state=all&per_page=1":
			return reply(200, "[]"), nil
		case "/repos/demo/service/git/ref/heads/test/only":
			doc, _ := json.Marshal(object{"ref": "refs/heads/test/only", "object": object{"type": "commit", "sha": sha}})
			return reply(200, string(doc)), nil
		default:
			t.Fatal("unexpected read")
			return nil, Denied
		}
	})
	if _, e := c.Probe(t.Context(), "test/only"); !errors.Is(e, Denied) || calls != 0 {
		t.Fatal("access probe inferred from public read")
	}
	if _, e := c.publicGitHubTarget(t.Context(), "test/..", sha); e == nil || calls != 0 {
		t.Fatal("invalid branch")
	}
	if v, e := c.publicGitHubTarget(t.Context(), "test/only", sha); e != nil || v != "17" || calls != 3 {
		t.Fatal(v, e)
	}
	if v, e := c.publicGitHubTarget(t.Context(), "test/only", strings.Repeat("b", 40)); !errors.Is(e, domain.ErrStale) || v != "" {
		t.Fatal("stale target")
	}
	private = true
	if _, e := c.publicGitHubTarget(t.Context(), "test/only", sha); !errors.Is(e, Denied) || calls != 7 {
		t.Fatal("private target")
	}
	c.Credentials = probeVault{}
	if _, e := c.publicGitHubTarget(t.Context(), "test/only", sha); e == nil || calls != 7 {
		t.Fatal("credentialed call")
	}
}
