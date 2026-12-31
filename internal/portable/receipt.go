package portable

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/pilot"
)

const repo = "obahamondev/Minka"
const workflow = ".github/workflows/pilot-portable.yml"
const candidateBranch = "experimental/pilot-42-"

var trustedInputs = map[string]string{
	workflow:                             "sha256:d6c3d94ef992785179532e1ee8a45f6f06e065465980cb9b830d2db18caea285",
	"ci/portable-check.sh":               "sha256:d11d1c05fa73f7af9ba95da93c62e04b897edc00ca12608c7152e4ae7080ceda",
	"ci/testdata/containment/Dockerfile": "sha256:beb5511cc6fb49b723f249aaffec7ec7ab8e1c6f379a0eae37e7b683e8542fb0",
}

type Evidence struct {
	Checkpoint
	SHA, Workflow, URL, Proof string
	Run, BuildJob, QAJob      int64
	Attempt, Passed           int
	Completed                 time.Time
}

type runInfo struct {
	ID                              int64
	RunAttempt                      int `json:"run_attempt"`
	Path, Status, Conclusion, Event string
	HeadSHA                         string `json:"head_sha"`
	HeadBranch                      string `json:"head_branch"`
	Repository                      struct {
		FullName string `json:"full_name"`
	}
}
type job struct {
	ID                       int64
	Run                      int64  `json:"run_id"`
	Attempt                  int    `json:"run_attempt"`
	HeadSHA                  string `json:"head_sha"`
	Name, Status, Conclusion string
	Completed                time.Time `json:"completed_at"`
	Steps                    []struct{ Name, Status, Conclusion string }
}
type jobs struct {
	Total int `json:"total_count"`
	Jobs  []job
}
type commit struct {
	SHA     string
	Parents []struct{ SHA string }
	Files   []struct{ Filename, Status string }
}

func (r runInfo) verify(cp Checkpoint, sha string, id int64, attempt int, head commit, list jobs) (Evidence, error) {
	var none Evidence
	if cp.Status != "waiting_for_independent_ci" || cp.Development == nil || cp.Basis != Basis || !domain.SHA(sha) ||
		r.ID != id || r.HeadSHA != sha || r.RunAttempt != attempt || r.Repository.FullName != repo ||
		!strings.HasPrefix(r.HeadBranch, candidateBranch) || r.Event != "push" || r.Path != workflow || r.Status != "completed" || r.Conclusion != "success" ||
		head.SHA != sha || len(head.Parents) != 1 || head.Parents[0].SHA != cp.Base || len(head.Files) != 1 || head.Files[0].Filename != CandidatePath ||
		head.Files[0].Status != "added" || list.Total != 2 || len(list.Jobs) != 2 {
		return none, domain.ErrDenied
	}
	proof := Evidence{Checkpoint: cp, SHA: sha, Workflow: workflow, Run: id, Attempt: attempt, URL: fmt.Sprintf("https://github.com/%s/actions/runs/%d/attempts/%d", repo, id, attempt)}
	for _, j := range list.Jobs {
		if j.ID <= 0 || j.Run != id || j.Attempt != attempt || j.HeadSHA != sha || j.Conclusion != "success" || j.Status != "completed" || j.Completed.IsZero() ||
			j.Completed.Before(cp.Development.Completed.Add(-2*time.Minute)) {
			return none, domain.ErrDenied
		}
		var kind string
		switch j.Name {
		case "PILOT-42 build":
			proof.BuildJob = j.ID
			kind = "build"
		case "PILOT-42 qa":
			proof.QAJob = j.ID
			kind = "qa"
		default:
			return none, domain.ErrDenied
		}
		bound, isolated := false, false
		for _, step := range j.Steps {
			if step.Conclusion != "success" || step.Status != "completed" {
				return none, domain.ErrDenied
			}
			switch step.Name {
			case "Bind reviewed candidate":
				bound = true
			case "Isolated " + kind:
				isolated = bound
			}
		}
		if !isolated {
			return none, domain.ErrDenied
		}
		if j.Completed.After(proof.Completed) {
			proof.Completed = j.Completed
		}
	}
	if proof.BuildJob == 0 || proof.QAJob == 0 || proof.BuildJob == proof.QAJob {
		return none, domain.ErrDenied
	}
	proof.Passed = 3
	proof.Status = "portable_checks_passed"
	proof.Proof = domain.Key("portable-evidence.v1", proof, trustedInputs)
	return proof, nil
}

// The controller contacts only public GitHub HTTPS endpoints. No token,
// redirect, custom API URL, supplied job result or local JSON proof.
func (x Run) Receipt(ctx context.Context, pin, sha string, id int64, attempt int) (Evidence, error) {
	var empty Evidence
	if !domain.SHA(sha) || id <= 0 || attempt < 1 {
		return empty, domain.ErrInvalid
	}
	s, e := x.open(pin)
	if e != nil {
		return empty, e
	}
	defer s.Close()
	cp, e := s.inspect()
	if e != nil || cp.Status != "waiting_for_independent_ci" {
		return empty, domain.ErrWait
	}
	proof, e := verifyActions(ctx, cp, s.req.Tests, sha, id, attempt)
	if e != nil {
		return empty, e
	}
	b, e := json.MarshalIndent(proof, "", "  ")
	if e != nil || domain.Sensitive(b) {
		return empty, domain.ErrCorrupt
	}
	name := fmt.Sprintf("portable-%d-%d.json", id, attempt)
	if e = s.project(name, append(b, '\n')); e != nil {
		return empty, e
	}
	return proof, nil
}

// Both the original controller and a receiving console must independently
// resolve the exact public commit and both jobs. A file is never a CI receipt.
func verifyActions(ctx context.Context, cp Checkpoint, tests, sha string, id int64, attempt int) (Evidence, error) {
	// Live controller checks always use direct, authenticated TLS.
	return collectActions(ctx, cp, tests, sha, id, attempt, &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}})
}

func collectActions(ctx context.Context, cp Checkpoint, tests, sha string, id int64, attempt int, transport *http.Transport) (Evidence, error) {
	var empty Evidence
	var e error
	if !domain.Digest(tests) || !domain.SHA(sha) || id <= 0 || attempt < 1 || cp.Status != "waiting_for_independent_ci" {
		return empty, domain.ErrInvalid
	}
	ctx, stop := context.WithTimeout(ctx, 45*time.Second)
	defer stop()
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	fetch := func(url string) ([]byte, error) {
		req, e := http.NewRequestWithContext(ctx, "GET", url, nil)
		if e != nil {
			return nil, domain.ErrInvalid
		}
		req.Header.Set("User-Agent", "Minka-portable-evidence")
		resp, e := client.Do(req)
		if e != nil {
			return nil, domain.ErrWait
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, domain.ErrWait
		}
		b, e := io.ReadAll(io.LimitReader(resp.Body, (2<<20)+1))
		if e != nil || len(b) > 2<<20 {
			return nil, domain.ErrInvalid
		}
		return b, nil
	}
	decode := func(path string, v any) error {
		b, e := fetch("https://api.github.com/repos/" + repo + path)
		if e != nil {
			return e
		}
		if json.Unmarshal(b, v) != nil {
			return domain.ErrCorrupt
		}
		return nil
	}
	var run runInfo
	var head commit
	var list jobs
	path := fmt.Sprintf("/actions/runs/%d/attempts/%d", id, attempt)
	if e = decode(path, &run); e != nil {
		return empty, e
	}
	if run.Status != "completed" {
		return empty, domain.ErrWait
	}
	if e = decode(path+"/jobs?per_page=10", &list); e != nil {
		return empty, e
	}
	if e = decode("/commits/"+sha, &head); e != nil {
		return empty, e
	}
	proof, e := run.verify(cp, sha, id, attempt, head, list)
	if e != nil {
		return empty, e
	}
	files := map[string]string{CandidatePath: cp.Candidate, "pilots/PILOT-42/main_test.go": tests, "pilots/PILOT-42/go.mod": domain.Hash([]byte(pilot.Module))}
	for k, v := range trustedInputs {
		files[k] = v
	}
	for path, want := range files {
		b, e := fetch("https://raw.githubusercontent.com/" + repo + "/" + sha + "/" + path)
		if e != nil {
			return empty, e
		}
		if domain.Hash(b) != want {
			return empty, domain.ErrCorrupt
		}
	}
	return proof, nil
}
