package tracker

import (
	"errors"
	"net/http"
	"testing"
	"time"
)

func TestScopedPageEvidence(t *testing.T) {
	c := Client{Binding: Binding{ID: "tracker", Project: "sample", Provider: "linear", Scope: "team-7", Ready: "ready"}, Target: Target{ResourceID: "team-7", ProjectID: "product-1"}, Credentials: vault{}, Now: func() time.Time { return time.Unix(100, 0) }}
	body := `{"data":{"issues":{"nodes":[]}}}`
	code := 200
	c.Transport = transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "https://api.linear.app/graphql" || r.Method != "POST" {
			t.Fatal("unexpected destination")
		}
		v := reply(code, body)
		if code == 400 || code == 200 {
			v.Header.Set("X-RateLimit-Requests-Reset", "175500")
		}
		return v, nil
	})
	for _, tc := range []string{
		body,
		`{"data":{"issues":{"nodes":[],"pageInfo":{"hasNextPage":true}}}}`,
		`{"data":{"issues":{"nodes":[],"pageInfo":{"hasNextPage":true,"endCursor":"repeated"}}}}`,
	} {
		body = tc
		if _, e := c.Discover(t.Context(), "repeated"); !errors.Is(e, Malformed) {
			t.Fatal("incomplete page", e)
		}
	}
	for _, status := range []int{400, 200} {
		code, body = status, `{"errors":[{"extensions":{"code":"RATELIMITED"}}],"data":{"issues":{"nodes":[],"pageInfo":{"hasNextPage":true,"endCursor":"skip"}}}}`
		var limited RetryAfter
		if page, e := c.Discover(t.Context(), ""); !errors.As(e, &limited) || limited.Delay != 76*time.Second || page.Next != "" {
			t.Fatal("throttle with partial data", status, e)
		}
	}

}
