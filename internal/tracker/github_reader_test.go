package tracker

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

type readerKey struct{}

func (readerKey) Resolve(context.Context, string, string) ([]byte, error) {
	return []byte("github_" + "pat_" + "sample"), nil
}

func TestPrivateIssueBoundary(t *testing.T) {
	const head = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const meta = `{"id":73,"full_name":"demo/service","owner":{"id":42},"private":true,"has_issues":true}`
	const ref = `{"ref":"refs/heads/main","object":{"type":"commit","sha":"` + head + `"}}`
	tests := []struct {
		name  string
		calls int
		ok    bool
	}{
		{"pinned", 3, true}, {"unknown dependencies", 3, true}, {"expired", 0, false}, {"future", 0, false}, {"too long", 0, false},
		{"classic", 0, false}, {"publisher", 0, false}, {"comments", 0, false}, {"repo moved", 1, false},
		{"not private", 1, false}, {"owner changed", 1, false}, {"moved ref", 2, false}, {"other issue", 3, false},
		{"wrong number", 3, false}, {"pull request", 3, false}, {"redirect", 1, false}, {"expires during read", 3, false},
		{"revoked", 1, false}, {"side channel", 0, false}, {"untrusted branch", 0, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := github()
			now := int64(100)
			c.Now = func() time.Time { return time.Unix(now, 0) }
			c.Target.ResourceID = "73"
			c.Credentials = readerKey{}
			limit := &GitHubReader{GitHubIssueLimit: GitHubIssueLimit{OwnerID: 42, Number: 17, ID: 900, Issued: 99, Until: 150}, Branch: "main", Head: head}
			c.GitHubOnly = limit
			called := 0
			repo, branch, ticket := meta, ref, issue
			switch tc.name {
			case "unknown dependencies":
				ticket = strings.Replace(ticket, `,"issue_dependencies_summary":{"blocked_by":0}`, "", 1)
			case "expired":
				now = limit.Until
			case "future":
				now = limit.Issued - 1
			case "too long":
				limit.Until = limit.Issued + 3601
			case "classic":
				c.Credentials = vault{}
			case "publisher":
				c.Binding.PublisherID = 42
			case "comments":
				c.Binding.AllowComments = true
			case "repo moved":
				repo = strings.Replace(repo, "73", "74", 1)
			case "not private":
				repo = strings.Replace(repo, "true", "false", 1)
			case "owner changed":
				repo = strings.Replace(repo, "42", "43", 1)
			case "moved ref":
				branch = strings.Replace(branch, head, strings.Repeat("b", 40), 1)
			case "other issue":
				ticket = strings.Replace(ticket, "900", "901", 1)
			case "wrong number":
				ticket = strings.ReplaceAll(ticket, "17", "18")
			case "pull request":
				ticket = `{"pull_request":{},` + ticket[1:]
			case "untrusted branch":
				limit.Branch = "../main"
			}
			c.Transport = transport(func(r *http.Request) (*http.Response, error) {
				routes := []string{"", "/git/ref/heads/main", "/issues/17"}
				if called >= len(routes) || r.Method != "GET" || r.URL.String() != "https://api.github.com/repos/demo/service"+routes[called] {
					t.Fatal("unexpected provider route")
				}
				called++
				switch tc.name {
				case "redirect":
					resp := reply(302, "")
					resp.Header.Set("Location", "https://example.invalid/")
					return resp, nil
				case "revoked":
					return reply(401, ""), nil
				case "expires during read":
					if called == 3 {
						now = limit.Until
					}
				}
				return reply(200, []string{repo, branch, ticket}[called-1]), nil
			})
			if tc.name == "side channel" {
				if _, err := c.Discover(t.Context(), ""); err == nil {
					t.Fatal("listing")
				}
				if err := c.call(t.Context(), "GET", "/issues/17", nil, nil, false); err == nil {
					t.Fatal("unpinned read")
				}
				if err := c.exchange(t.Context(), "POST", "/issues", object{}, nil, "create"); err == nil {
					t.Fatal("external write")
				}
				if called != 0 {
					t.Fatal("provider contacted")
				}
				return
			}
			conn, page, err := c.ReadGitHubIssue(t.Context(), limit.Branch)
			if called != tc.calls || tc.ok != (err == nil) {
				t.Fatalf("calls %d err %v", called, err)
			}
			if tc.ok {
				if conn.Head != head || len(page.Items) != 1 || page.Next != "" || page.Items[0].DependenciesKnown == (tc.name == "unknown dependencies") {
					t.Fatal("wrong projection")
				}
			} else if conn.Resource != "" || len(page.Items) != 0 {
				t.Fatal("partial receipt")
			}
		})
	}
}
