package tracker

import (
	"errors"
	"fmt"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/store"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestProtectedMergeReceipt(t *testing.T) {
	head := strings.Repeat("1", 40)
	base := strings.Repeat("2", 40)
	final := strings.Repeat("3", 40)
	tree := strings.Repeat("4", 40)
	now := time.Date(2026, 1, 1, 0, 5, 0, 0, time.UTC)
	gate := store.Window{Subject: domain.Key("approval"), Issued: now.Unix() - 120, Expires: now.Unix() + 300}
	policy := ReviewPolicy{Base: "main", Reviewers: []int64{4}, Mergers: []int64{9}, Checks: []RequiredCheck{{"build", 42}}}
	for _, tc := range []string{"merge", "squash", "still-open", "branch-moved", "tree-changed", "base-changed", "unprotected", "outside-window", "wrong-actor", "new-check", "different-spec"} {
		t.Run(tc, func(t *testing.T) {
			c := github()
			c.PublicRead = true
			c.Credentials = nil
			c.Now = func() time.Time { return now }
			closed := false
			c.Transport = transport(func(r *http.Request) (*http.Response, error) {
				if r.Method != "GET" || r.Header.Get("Authorization") != "" {
					t.Fatal("unexpected authority")
				}
				switch {
				case strings.HasSuffix(r.URL.Path, "/reviews"):
					return reply(200, fmt.Sprintf(`[{"id":7,"state":"APPROVED","commit_id":%q,"user":{"id":4}}]`, head)), nil
				case strings.HasSuffix(r.URL.Path, "/check-runs"):
					id := 12
					if closed && tc == "new-check" {
						id++
					}
					return reply(200, fmt.Sprintf(`{"total_count":1,"check_runs":[{"id":%d,"head_sha":%q,"name":"build","status":"completed","conclusion":"success","completed_at":"2026-01-01T00:00:00Z","app":{"id":42}}]}`, id, head)), nil
				case strings.HasSuffix(r.URL.Path, "/git/commits/"+head):
					return reply(200, fmt.Sprintf(`{"sha":%q,"tree":{"sha":%q}}`, head, tree)), nil
				case strings.HasSuffix(r.URL.Path, "/git/commits/"+final):
					tr := tree
					if tc == "tree-changed" {
						tr = base
					}
					parent := base
					if tc == "base-changed" {
						parent = head
					}
					extra := fmt.Sprintf(`,{"sha":%q}`, head)
					if tc == "squash" {
						extra = ""
					}
					return reply(200, fmt.Sprintf(`{"sha":%q,"tree":{"sha":%q},"parents":[{"sha":%q}%s]}`, final, tr, parent, extra)), nil
				case strings.HasSuffix(r.URL.Path, "/branches/main"):
					tip := final
					if tc == "branch-moved" {
						tip = base
					}
					return reply(200, fmt.Sprintf(`{"protected":%t,"name":"main","commit":{"sha":%q}}`, tc != "unprotected", tip)), nil
				case strings.HasSuffix(r.URL.Path, "/pulls/17"):
					data := `"state":"open"`
					if closed && tc != "still-open" {
						merger := 9
						if tc == "wrong-actor" {
							merger = 3
						}
						at := now.Add(-time.Minute)
						if tc == "outside-window" {
							at = now.Add(-3 * time.Minute)
						}
						data = fmt.Sprintf(`"state":"closed","merged":true,"merged_by":{"id":%d},"merge_commit_sha":%q,"merged_at":%q`, merger, final, at.Format(time.RFC3339))
					}
					return reply(200, fmt.Sprintf(`{%s,"user":{"id":3},"base":{"sha":%q,"ref":"main","repo":{"full_name":"demo/service"}},"head":{"sha":%q,"repo":{"full_name":"demo/service"}}}`, data, base, head)), nil
				}
				t.Fatal("unexpected route")
				return nil, Denied
			})
			spec := domain.Key("spec")
			prior, e := c.Pull(t.Context(), 17, head, spec, policy)
			if e != nil {
				t.Fatal(e)
			}
			closed = true
			if tc == "different-spec" {
				spec = domain.Key("new spec")
			}
			got, e := c.Merged(t.Context(), 17, spec, prior, policy, gate)
			if (tc == "merge" || tc == "squash") != (e == nil) || tc == "still-open" && !errors.Is(e, domain.ErrWait) || e == nil && (!domain.Digest(got.Subject) || got.Final != final) {
				t.Fatal(got, e)
			}
		})
	}
}
