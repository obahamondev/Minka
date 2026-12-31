package tracker

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"slices"
	"time"

	"github.com/obahamondev/Minka"
	"github.com/obahamondev/Minka/internal/domain"
)

const IntegrationBranch = "codex/product-integration"

// ReviewBranch is authorized for public check receipts only. Release gates
// continue to pin IntegrationBranch and never accept this review branch.
const ReviewBranch = "codex/readiness-review"
const IntegrationRepo = "obahamondev/Minka"

type requiredJob struct {
	name  string
	steps []string
}
type suiteContract struct {
	workflow string
	inputs   []string
	jobs     []requiredJob
}

// Each workflow proves a different property. None substitutes for the
// candidate workflow, authorizes a worker, or promotes a deployment.
var suites = map[string]suiteContract{
	"integration": {
		".github/workflows/product-integration.yml",
		[]string{".github/workflows/minka-ci.yml", "ci/check-catalog-policies.sh", "ci/check-postgres.sh"},
		[]requiredJob{
			{"checks / checks", []string{"Bind to the invoking workflow commit", "Verify locked sources, compile and run the required suite"}},
			{"Verify private catalog policies on disposable PostgreSQL", []string{
				"Exercise owner and cross-user database and file policy boundaries",
				"Verify controller storage parity and round trip over local TLS",
				"Verify AWS delivery contracts without credentials",
			}},
		},
	},
	"qualification": {
		".github/workflows/minka-qualification.yml",
		[]string{"ci/qualify-image.sh", "ci/qualify-arm.sh", "ci/qualify-service.sh", "ci/qualify-service-probe.go.txt", "ci/qualify-cdk.sh", "ci/qualify-template.go.txt", "ci/qualify-scan.sh", "ci/prepare-operator.sh", "ci/check-console.go", "Dockerfile", ".dockerignore", "frontend/scripts/bundle.mjs", "frontend/scripts/pilot.mjs", "ci/qualify-cdk.sha256", "ci/qualify-plans.sha256"},
		[]requiredJob{
			{"race", []string{"Pin the revision and verify locked Go modules", "Verify the controller under the Go race detector"}},
			{"template", []string{"Synthesize and compare CDK templates without network or account", "Preserve the two execution-blocked, account-neutral review plans"}},
			{"arm-validation", []string{"Rebuild, scan and run the isolated ARM64 acceptance image", "Preserve ARM64 aggregate checks without executable content", "Inspect and probe the isolated ARM64 service by digest", "Preserve service health, inventory and scan without executable content"}},
			{"image", []string{"Rebuild console, static executable and offline image twice", "Scan only the local archive and produce the software inventory", "Preserve the inventory and aggregate results"}},
		},
	},
	"browser": {
		".github/workflows/minka-ui-check.yml",
		[]string{"frontend/scripts/smoke.mjs", "frontend/scripts/local-live.mjs", "frontend/scripts/tracker-browser.mjs", "internal/console/tracker_browser_test.go", "frontend/scripts/pilot.mjs", "frontend/scripts/verify-pilot.mjs", "frontend/pilot/fallback.css", "frontend/scripts/verify-entry.mjs", "frontend/scripts/accessibility.mjs", "frontend/quality/package.json", "frontend/quality/package-lock.json", "internal/portable/history/pilot-42.json", "frontend/scripts/guide/export.mjs", "frontend/scripts/scale.mjs", "internal/console/scale_test.go", "ci/check-console.go", "ci/check-reader.py", "desktop/reader.py"},
		[]requiredJob{{"console", []string{"Verify locked frontend and typecheck", "Verify reviewed bundled Go control plane", "Verify the hosted browser and revision", "Verify tracker admission and revocation with in-process GitHub data", "Verify actual browser-to-Go journey and offline evidence", "Measure the bundled console at 1000 tickets and 20000 events", "Lint the console, offline reader and browser scripts", "Preserve verified synthetic screenshots and self-contained tour"}}},
	},
	"macos": {
		".github/workflows/minka-native-check.yml",
		[]string{"ci/package-operator.sh", "ci/check-console.go", "frontend/scripts/pilot.mjs", "internal/portable/history/pilot-42.json",
			"desktop/MinkaDesk.swift", "desktop/Rehearsal.swift", "desktop/Start.command", "desktop/build.sh", "desktop/GitHub.command", "desktop/reader.py"},
		[]requiredJob{{"mac-control", []string{
			"Install locked local UI packages without lifecycle scripts",
			"Check the local launcher and typecheck its native review windows",
			"Verify native SQLite, HTTPS control plane and strict worker boundary",
		}}},
	},
}

type SuiteReceipt struct {
	Suite, Repository, Branch, SHA, Workflow, Conclusion, URL, Proof string
	Run, Attempt                                                     int64
	Jobs                                                             []SuiteJob
	Inputs                                                           map[string]string
}
type SuiteJob struct {
	ID                 int64
	Name, URL          string
	Started, Completed time.Time
	Steps              []string
}

// ReviewArchiveMatches checks the internal consistency of an offline copy,
// including the reviewed workflow inputs in this binary. It conveys no
// identity, online status, provider or release permission.
func (r SuiteReceipt) ReviewArchiveMatches(suite, revision string) bool {
	spec, ok := suites[suite]
	if !ok || r.Suite != suite || r.Branch != ReviewBranch || r.Repository != IntegrationRepo ||
		!domain.SHA(revision) || r.SHA != revision || r.Workflow != spec.workflow || r.Conclusion != "success" ||
		r.Run < 1 || r.Attempt < 1 || len(r.Jobs) != len(spec.jobs) || len(r.Inputs) != len(spec.inputs)+1 ||
		r.URL != fmt.Sprintf("https://github.com/%s/actions/runs/%d/attempts/%d", IntegrationRepo, r.Run, r.Attempt) {
		return false
	}
	proof := r.Proof
	r.Proof = ""
	if !domain.Digest(proof) || proof != domain.Key("minka.ci.suite.v1", r) {
		return false
	}
	ids := map[int64]bool{}
	for i, want := range spec.jobs {
		j := r.Jobs[i]
		if j.ID < 1 || ids[j.ID] || j.Name != want.name || !slices.Equal(j.Steps, want.steps) ||
			j.Started.IsZero() || j.Completed.Before(j.Started) ||
			j.URL != fmt.Sprintf("https://github.com/%s/actions/runs/%d/job/%d", IntegrationRepo, r.Run, j.ID) {
			return false
		}
		ids[j.ID] = true
	}
	for _, path := range append([]string{spec.workflow}, spec.inputs...) {
		b, err := minka.IntegrationInput(path)
		if err != nil || r.Inputs[path] != domain.Hash(b) {
			return false
		}
	}
	return true
}

type suiteRepo struct {
	FullName string `json:"full_name"`
	Private  *bool
}

func (r suiteRepo) public() bool {
	return r.FullName == IntegrationRepo && r.Private != nil && !*r.Private
}

type suiteRun struct {
	ID                              int64
	Event, Status, Conclusion, Path string
	Branch                          string `json:"head_branch"`
	SHA                             string `json:"head_sha"`
	Attempt                         int64  `json:"run_attempt"`
	Repository                      suiteRepo
	Source                          suiteRepo `json:"head_repository"`
}
type jobResult struct {
	ID                       int64
	Run                      int64  `json:"run_id"`
	Attempt                  int64  `json:"run_attempt"`
	SHA                      string `json:"head_sha"`
	Name, Status, Conclusion string
	Started                  time.Time `json:"started_at"`
	Completed                time.Time `json:"completed_at"`
	Steps                    []struct {
		Name, Status, Conclusion string
		Number                   int
	}
}

func (j jobResult) verified(run suiteRun, need requiredJob) (SuiteJob, error) {
	if j.ID < 1 || j.Name != need.name || j.Run != run.ID || j.Attempt != run.Attempt || j.SHA != run.SHA ||
		j.Status != "completed" || j.Conclusion != "success" || j.Started.IsZero() || j.Completed.Before(j.Started) {
		return SuiteJob{}, Denied
	}
	matched, last := 0, 0
	for _, s := range j.Steps {
		for idx, name := range need.steps {
			if s.Name != name {
				continue
			}
			if idx != matched || s.Number <= last || s.Status != "completed" || s.Conclusion != "success" {
				return SuiteJob{}, Denied
			}
			matched++
			last = s.Number
		}
	}
	if matched != len(need.steps) {
		return SuiteJob{}, Denied
	}
	return SuiteJob{ID: j.ID, Name: j.Name, Started: j.Started, Completed: j.Completed,
		Steps: append([]string{}, need.steps...), URL: fmt.Sprintf("https://github.com/%s/actions/runs/%d/job/%d", IntegrationRepo, j.Run, j.ID)}, nil
}

// SuiteCheck reads a specific public push. Branch, file paths, job names and
// inputs are closed over the reviewed suite. No provider credential is used.
func (c Client) SuiteCheck(ctx context.Context, suite, branch, sha string, id int64) (SuiteReceipt, error) {
	var empty SuiteReceipt
	spec, ok := suites[suite]
	if !ok || c.Binding.Provider != "github" || c.Binding.AllowComments || !c.PublicRead || c.Credentials != nil ||
		c.Binding.Scope != IntegrationRepo || (branch != IntegrationBranch && branch != ReviewBranch) || !domain.SHA(sha) || id < 1 {
		return empty, Denied
	}
	path := fmt.Sprintf("/actions/runs/%d", id)
	read := func() (suiteRun, error) {
		var r suiteRun
		if e := c.call(ctx, "GET", path, nil, &r, false); e != nil {
			return r, e
		}
		if r.ID != id || r.Event != "push" || r.Branch != branch || r.SHA != sha || r.Path != spec.workflow || r.Attempt < 1 ||
			!r.Repository.public() || !r.Source.public() {
			return r, domain.ErrStale
		}
		if r.Status != "completed" {
			return r, domain.ErrWait
		}
		if r.Conclusion != "success" {
			return r, Denied
		}
		return r, nil
	}
	run, e := read()
	if e != nil {
		return empty, e
	}
	receipt, e := c.checkJobEvidence(ctx, run, spec, suite)
	if e != nil {
		return empty, e
	}
	// A second run read catches an intervening retry or cancellation.
	last, e := read()
	if e != nil {
		return empty, e
	}
	if domain.Key(last) != domain.Key(run) {
		return empty, domain.ErrStale
	}
	receipt.Proof = domain.Key("minka.ci.suite.v1", receipt)
	return receipt, nil
}

// checkJobEvidence reads only the exact attempt selected by an authenticated
// run read. Callers retain their own event, branch and approval requirements.
func (c Client) checkJobEvidence(ctx context.Context, run suiteRun, spec suiteContract, suite string) (SuiteReceipt, error) {
	var empty SuiteReceipt
	id, branch, sha := run.ID, run.Branch, run.SHA
	path := fmt.Sprintf("/actions/runs/%d", id)
	var page struct {
		Count int `json:"total_count"`
		Jobs  []jobResult
	}
	if e := c.call(ctx, "GET", fmt.Sprintf("%s/attempts/%d/jobs?per_page=100", path, run.Attempt), nil, &page, false); e != nil {
		return empty, e
	}
	if page.Count != len(spec.jobs) || len(page.Jobs) != page.Count {
		return empty, Denied
	}
	receipt := SuiteReceipt{Suite: suite, Repository: IntegrationRepo, Branch: branch, SHA: sha, Workflow: run.Path, Conclusion: run.Conclusion, Run: run.ID, Attempt: run.Attempt,
		URL: fmt.Sprintf("https://github.com/%s/actions/runs/%d/attempts/%d", IntegrationRepo, id, run.Attempt), Inputs: map[string]string{}}
	seen := map[int64]bool{}
	for _, need := range spec.jobs {
		matched := false
		for _, j := range page.Jobs {
			if j.Name != need.name {
				continue
			}
			verified, e := j.verified(run, need)
			if e != nil || matched || seen[j.ID] {
				return empty, Denied
			}
			matched = true
			seen[j.ID] = true
			receipt.Jobs = append(receipt.Jobs, verified)
		}
		if !matched {
			return empty, Denied
		}
	}
	if len(receipt.Jobs) != len(spec.jobs) {
		return empty, Denied
	}
	for _, name := range append([]string{spec.workflow}, spec.inputs...) {
		var src struct{ Type, Path, Encoding, Content string }
		if e := c.call(ctx, "GET", "/contents/"+name+"?ref="+sha, nil, &src, false); e != nil {
			return empty, e
		}
		expected, e := minka.IntegrationInput(name)
		if e != nil || src.Type != "file" || src.Path != name || src.Encoding != "base64" {
			return empty, domain.ErrStale
		}
		actual, e := base64.StdEncoding.DecodeString(src.Content)
		if e != nil || !bytes.Equal(actual, expected) {
			return empty, domain.ErrStale
		}
		receipt.Inputs[name] = domain.Hash(actual)
	}
	return receipt, nil
}
