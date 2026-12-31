package tracker

import (
	"errors"
	"fmt"
	"github.com/obahamondev/Minka/internal/domain"
	"net/http"
	"strings"
	"testing"
)

func TestDevelopmentProof(t *testing.T) {
	sha := strings.Repeat("1", 40)
	run := fmt.Sprintf(`{"id":77,"head_branch":"codex/core-fixture","head_sha":"%s","event":"push","path":".github/workflows/development.yml","status":"completed","conclusion":"success","run_attempt":1,"repository":{"full_name":"demo/service"},"head_repository":{"full_name":"demo/service"}}`, sha)
	jobs := fmt.Sprintf(`{"total_count":1,"jobs":[{"id":12,"run_attempt":1,"run_id":77,"head_sha":"%s","status":"completed","conclusion":"success","name":"verify / checks","completed_at":"2026-01-01T00:00:00Z","steps":[{"name":"Bind to the invoking workflow commit","status":"completed","conclusion":"success"},{"name":"Verify locked sources, compile and run the required suite","status":"completed","conclusion":"success"}]}]}`, sha)
	for _, tc := range []struct {
		name, first, job, last string
		want                   error
	}{
		{"pass", run, jobs, run, nil},
		{"running", strings.Replace(run, "completed", "in_progress", 1), jobs, run, domain.ErrWait},
		{"wrong_sha", strings.Replace(run, sha, strings.Repeat("2", 40), 1), jobs, run, domain.ErrStale},
		{"skipped", run, strings.Replace(jobs, "success", "skipped", 1), run, Denied},
		{"rerun", run, jobs, strings.Replace(run, `"run_attempt":1`, `"run_attempt":2`, 1), domain.ErrStale},
		{"job_from_other_run", run, strings.Replace(jobs, `"run_id":77`, `"run_id":78`, 1), run, Denied},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := github()
			c.PublicRead = true
			c.Credentials = nil
			reads := 0
			c.Transport = transport(func(r *http.Request) (*http.Response, error) {
				if r.Method != "GET" || r.Header.Get("Authorization") != "" {
					t.Fatal("credential or mutation on public path")
				}
				if strings.HasSuffix(r.URL.Path, "/attempts/1/jobs") {
					return reply(200, tc.job), nil
				}
				reads++
				if reads == 1 {
					return reply(200, tc.first), nil
				}
				return reply(200, tc.last), nil
			})
			receipt, e := c.DevelopmentCheck(t.Context(), "codex/core-fixture", sha, 77)
			if !errors.Is(e, tc.want) || e == nil && (!domain.Digest(receipt.Proof) || receipt.Job != 12) {
				t.Fatal(receipt, e)
			}
			if tc.name == "pass" {
				if _, e := c.FullDevelopmentCheck(t.Context(), "codex/core-fixture", sha, 77); !errors.Is(e, Denied) {
					t.Fatal("partial proof accepted", e)
				}
			}
			if e = c.call(t.Context(), "POST", "/issues", nil, nil, true); !errors.Is(e, Denied) {
				t.Fatal(e)
			}
		})
	}
}
