package tracker

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/obahamondev/Minka"
	"github.com/obahamondev/Minka/internal/domain"
)

func TestSuiteReceipt(t *testing.T) {
	sha := strings.Repeat("1", 40)
	for suite, spec := range suites {
		t.Run(suite, func(t *testing.T) {
			for _, scenario := range []string{"pass", "review pass", "wrong branch", "missing visibility", "wrong attempt", "step skipped", "changed input", "rerun", "duplicate job", "reordered step", "rate limit", "missing last input", "missing last check"} {
				t.Run(scenario, func(t *testing.T) {
					requested := IntegrationBranch
					if scenario == "review pass" {
						requested = ReviewBranch
					}
					c := github()
					c.PublicRead = true
					c.Credentials = nil
					c.Binding.Scope = IntegrationRepo
					prefix := "/repos/" + IntegrationRepo
					reads := 0
					c.Transport = transport(func(req *http.Request) (*http.Response, error) {
						if req.Host != "api.github.com" || req.Method != "GET" || req.Header.Get("Authorization") != "" || !strings.HasPrefix(req.URL.Path, prefix+"/") {
							t.Fatal("unexpected network destination")
						}
						path := strings.TrimPrefix(req.URL.Path, prefix)
						answer := func(o any) (*http.Response, error) {
							b, e := json.Marshal(o)
							if e != nil {
								t.Fatal(e)
							}
							return reply(200, string(b)), nil
						}
						switch path {
						case "/actions/runs/42":
							reads++
							repo := object{"full_name": IntegrationRepo, "private": false}
							if scenario == "missing visibility" {
								delete(repo, "private")
							}
							attempt := 1
							if scenario == "rerun" && reads == 2 {
								attempt++
							}
							branch := requested
							if scenario == "wrong branch" {
								branch = "main"
							}
							return answer(object{"id": 42, "head_branch": branch, "head_sha": sha, "event": "push", "path": spec.workflow, "status": "completed", "conclusion": "success", "run_attempt": attempt, "repository": repo, "head_repository": repo})
						case "/actions/runs/42/attempts/1/jobs":
							jobs := []object{}
							for i, need := range spec.jobs {
								steps := []object{}
								for j, name := range need.steps {
									steps = append(steps, object{"name": name, "number": j + 1, "status": "completed", "conclusion": "success"})
								}
								jobs = append(jobs, object{"id": 7 + i, "run_id": 42, "run_attempt": 1, "head_sha": sha, "name": need.name, "status": "completed", "conclusion": "success", "started_at": "2026-12-01T00:02:00Z", "completed_at": "2026-12-01T00:03:00Z", "steps": steps})
							}
							steps := jobs[0]["steps"].([]object)
							switch scenario {
							case "missing last check":
								jobs[0]["steps"] = steps[:len(steps)-1]
							case "wrong attempt":
								jobs[0]["run_attempt"] = 2
							case "step skipped":
								steps[0]["conclusion"] = "skipped"
							case "reordered step":
								steps[0], steps[1] = steps[1], steps[0]
							case "duplicate job":
								if len(jobs) == 1 {
									jobs = append(jobs, jobs[0])
								} else {
									jobs[1] = jobs[0]
								}
							}
							return answer(object{"jobs": jobs, "total_count": len(jobs)})
						default:
							if !strings.HasPrefix(path, "/contents/") || req.URL.RawQuery != "ref="+sha {
								t.Fatal("unpinned file")
							}
							name := strings.TrimPrefix(path, "/contents/")
							data, e := minka.IntegrationInput(name)
							if e != nil {
								t.Fatal(e)
							}
							if scenario == "changed input" || scenario == "missing last input" && name == spec.inputs[len(spec.inputs)-1] {
								data = append(data, ' ')
							}
							if scenario == "rate limit" {
								r := reply(403, "{}")
								r.Header.Set("Retry-After", "60")
								return r, nil
							}
							return answer(object{"path": name, "type": "file", "encoding": "base64", "content": base64.StdEncoding.EncodeToString(data)})
						}
					})
					r, e := c.SuiteCheck(t.Context(), suite, requested, sha, 42)
					if scenario == "pass" || scenario == "review pass" {
						if e != nil || !domain.Digest(r.Proof) || len(r.Jobs) != len(spec.jobs) || len(r.Inputs) != len(spec.inputs)+1 || reads != 2 || r.Attempt != 1 {
							t.Fatal("missing evidence", e)
						}
						if r.ReviewArchiveMatches(suite, sha) != (requested == ReviewBranch) || r.ReviewArchiveMatches(suite, strings.Repeat("0", 40)) {
							t.Fatal("offline evidence crossed the branch or revision")
						}
						if requested == ReviewBranch {
							r.Jobs[0].Steps = nil
							r.Proof = ""
							r.Proof = domain.Key("minka.ci.suite.v1", r)
							if r.ReviewArchiveMatches(suite, sha) {
								t.Fatal("archived proof omitted a required step")
							}
						}
					} else if e == nil || r.Proof != "" {
						t.Fatal("accepted incomplete proof")
					}
					var limited RetryAfter
					if scenario == "rate limit" && !errors.As(e, &limited) {
						t.Fatal("lost retry guidance")
					}
				})
			}
		})
	}
}
