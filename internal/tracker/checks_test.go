package tracker

import (
	"fmt"
	"github.com/obahamondev/Minka/internal/domain"
	"net/http"
	"strings"
	"testing"
)

func TestHeadReviewAndCheckBinding(t *testing.T) {
	head := "431dff1773ff8d991c3494966511c099733a6c0e"
	base := "18aa8b079a5f5f251788b77a7f87091be63d31f0"
	for _, mode := range []string{"pass", "other-app", "moved-head", "skipped", "old-review", "changes", "changed-review"} {
		t.Run(mode, func(t *testing.T) {
			c := github()
			reads := 0
			reviewReads := 0
			c.Transport = transport(func(r *http.Request) (*http.Response, error) {
				if r.Method != "GET" {
					t.Fatal("mutation")
				}
				switch {
				case strings.HasSuffix(r.URL.Path, "/reviews"):
					sha := head
					if mode == "old-review" {
						sha = base
					}
					extra := ""
					reviewReads++
					if mode == "changes" || mode == "changed-review" && reviewReads > 1 {
						extra = `,{"id":34,"state":"CHANGES_REQUESTED","user":{"id":4}}`
					}
					return reply(200, fmt.Sprintf(`[{"id":33,"state":"APPROVED","commit_id":%q,"user":{"id":4}}%s]`, sha, extra)), nil
				case strings.HasSuffix(r.URL.Path, "/check-runs"):
					id := 42
					status := "success"
					if mode == "other-app" {
						id++
					}
					if mode == "skipped" {
						status = "skipped"
					}
					return reply(200, fmt.Sprintf(`{"total_count":1,"check_runs":[{"id":1,"head_sha":%q,"name":"build","status":"completed","conclusion":%q,"completed_at":"2026-01-01T00:00:00Z","app":{"id":%d}}]}`, head, status, id)), nil
				default:
					reads++
					sha := head
					if mode == "moved-head" && reads > 1 {
						sha = base
					}
					return reply(200, fmt.Sprintf(`{"state":"open","user":{"id":3},"base":{"sha":%q,"ref":"main","repo":{"full_name":"demo/service"}},"head":{"sha":%q,"repo":{"full_name":"demo/service"}}}`, base, sha)), nil
				}
			})
			out, e := c.Pull(t.Context(), 17, head, domain.Key("spec"), ReviewPolicy{Base: "main", Reviewers: []int64{4}, Checks: []RequiredCheck{{"build", 42}}})
			if (e == nil) != (mode == "pass") || e == nil && !domain.Digest(out.Subject) {
				t.Fatal(e, out)
			}
		})
	}
}
