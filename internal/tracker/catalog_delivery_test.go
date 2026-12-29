package tracker

import (
	"encoding/base64"
	"encoding/json"
	"github.com/obahamondev/Minka"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/release"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestProtectedCatalogDispatch(t *testing.T) {
	sha := strings.Repeat("a", 40)
	start := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	sec := func(n int) time.Time { return start.Add(time.Duration(n) * time.Second) }
	no := false
	build := release.CatalogBuild{Version: 1, Source: strings.Repeat("b", 40), Manifest: domain.Key("review"), Spec: domain.Key("spec"), Digest: domain.Key("build"), Run: "42", Team: release.CatalogVercelTeam, Project: release.CatalogVercelProject, Supabase: release.CatalogSupabaseRef}
	facts := release.CatalogStageFacts{Stage: release.CatalogStageRecord{CatalogBuild: build, Deployment: "dpl_fixture", URL: "https://synthetic.vercel.app", Target: "staging", State: "READY", TrafficPromoted: &no, Verified: sec(46)}, StageArchive: domain.Key("stageZIP"), SmokeArchive: domain.Key("smokeZIP"), StageSize: 1254, SmokeSize: 4138, SmokeDigest: domain.Key("smoke"), AccessDigest: domain.Key("access"), FirstHTTP: sec(61), HTTPFinished: sec(68), Finished: sec(71), HTTPChecks: 25, DirectChecks: 10}
	for _, scenario := range []string{"ok", "push", "missing approval", "self", "rejected", "same environment", "bad job", "early smoke", "changed script", "expired", "new ZIP", "wrong size", "absent build", "stale attempt", "retry"} {
		t.Run(scenario, func(t *testing.T) {
			c := github()
			c.PublicRead = true
			c.Credentials = nil
			c.Binding.Scope = IntegrationRepo
			c.Now = func() time.Time { return sec(160) }
			reads := 0
			c.Transport = transport(func(req *http.Request) (*http.Response, error) {
				if req.Host != "api.github.com" || req.Method != "GET" || req.Header.Get("Authorization") != "" {
					t.Fatal("unexpected network boundary")
				}
				path := strings.TrimPrefix(req.URL.Path, "/repos/"+IntegrationRepo)
				send := func(v any) (*http.Response, error) { b, _ := json.Marshal(v); return reply(200, string(b)), nil }
				user := func(id int) object { return object{"id": id, "type": "User"} }
				switch path {
				case "/actions/runs/42":
					reads++
					repo := object{"full_name": IntegrationRepo, "private": false}
					run := object{"id": 42, "head_branch": IntegrationBranch, "head_sha": sha, "event": "workflow_dispatch", "path": catalogDelivery.workflow, "status": "completed", "conclusion": "success", "run_attempt": 1, "repository": repo, "head_repository": repo, "actor": user(50), "triggering_actor": user(50)}
					if scenario == "push" {
						run["event"] = "push"
					}
					if scenario == "retry" && reads > 1 {
						run["run_attempt"] = 2
					}
					return send(run)
				case "/actions/runs/42/attempts/1/jobs":
					var jobs []object
					for i, need := range catalogDelivery.jobs {
						var steps []object
						for j, s := range need.steps {
							steps = append(steps, object{"name": s, "number": j + 1, "status": "completed", "conclusion": "success"})
						}
						jobs = append(jobs, object{"id": 200 + i, "head_sha": sha, "run_id": 42, "run_attempt": 1, "name": need.name, "started_at": sec(20 * i), "completed_at": sec(20*i + 15), "status": "completed", "conclusion": "success", "steps": steps})
					}
					if scenario == "bad job" {
						jobs[3]["conclusion"] = "skipped"
					}
					if scenario == "early smoke" {
						jobs[3]["started_at"] = sec(66)
					}
					return send(object{"total_count": len(jobs), "jobs": jobs})
				case "/actions/runs/42/approvals":
					var approvals []object
					for i, name := range []string{"minka-catalog-release", "minka-catalog-smoke"} {
						approvals = append(approvals, object{"state": "approved", "user": user(101 + i), "environments": []object{{"id": 301 + i, "name": name}}})
					}
					switch scenario {
					case "self":
						approvals[0]["user"] = user(50)
					case "missing approval":
						approvals = approvals[:1]
					case "rejected":
						approvals[1]["state"] = "rejected"
					case "same environment":
						approvals[1] = approvals[0]
					}
					return send(approvals)
				case "/actions/runs/42/artifacts":
					var files []object
					for i, name := range []string{"prebuilt", "stage", "smoke"} {
						files = append(files, object{"id": 401 + i, "name": "catalog-" + name + "-42-1", "size_in_bytes": []int64{5941, facts.StageSize, facts.SmokeSize}[i],
							"expired": false, "digest": []string{domain.Key("prebuilt"), facts.StageArchive, facts.SmokeArchive}[i], "workflow_run": object{"id": 42, "repository_id": 91, "head_repository_id": 91, "head_sha": sha, "head_branch": IntegrationBranch}})
					}
					switch scenario {
					case "expired":
						files[2]["expired"] = true
					case "new ZIP":
						files[2]["digest"] = domain.Key("other")
					case "wrong size":
						files[1]["size_in_bytes"] = 19
					case "absent build":
						files = files[1:]
					case "stale attempt":
						files[1]["name"] = "catalog-stage-42-2"
					}
					return send(object{"total_count": len(files), "artifacts": files})
				}
				name := strings.TrimPrefix(path, "/contents/")
				b, e := minka.IntegrationInput(name)
				if e != nil || req.URL.Query().Get("ref") != sha {
					t.Fatal("unknown workflow input")
				}
				if scenario == "changed script" && name == "ci/catalog-release.py" {
					b = []byte("changed")
				}
				return send(object{"type": "file", "path": name, "encoding": "base64", "content": base64.StdEncoding.EncodeToString(b)})
			})
			receipt, e := c.VerifyCatalogDelivery(t.Context(), sha, facts, sec(-5))
			if scenario != "ok" {
				if e == nil || receipt.Proof != "" {
					t.Fatal("unexpected evidence")
				}
				return
			}
			if e != nil || reads != 2 || !receipt.Consistent(sha, facts) {
				t.Fatal("public dispatch verification", e)
			}
			changed := facts
			changed.Stage.URL = "https://other.vercel.app"
			if receipt.Consistent(sha, changed) {
				t.Fatal("receipt reused for a different URL")
			}
		})
	}
}
