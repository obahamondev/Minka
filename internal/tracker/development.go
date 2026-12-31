package tracker

import (
	"context"
	"fmt"
	"github.com/obahamondev/Minka/internal/domain"
	"time"
)

// DevelopmentReceipt records read-only CI evidence. It grants no permission
// to merge or publish. The job and its attempt must belong to this push.
type DevelopmentReceipt struct {
	Repository, Branch, SHA, Workflow, Conclusion, URL, Proof string
	Run, Attempt, Job                                         int64
	Completed                                                 time.Time
	Started                                                   time.Time
	JobSeconds                                                *int64
	VerifiedSteps                                             []string
}
type repository struct {
	Name    string `json:"full_name"`
	Private bool
}
type runSummary struct {
	ID                              int64
	Event, Status, Conclusion, Path string
	Branch                          string `json:"head_branch"`
	Head                            string `json:"head_sha"`
	Attempt                         int64  `json:"run_attempt"`
	Repository                      repository
	Source                          repository `json:"head_repository"`
}

func (c Client) DevelopmentCheck(ctx context.Context, branch, sha string, id int64) (DevelopmentReceipt, error) {
	return c.developmentCheck(ctx, branch, sha, id, false, false)
}

func (c Client) FullDevelopmentCheck(ctx context.Context, branch, sha string, id int64) (DevelopmentReceipt, error) {
	return c.developmentCheck(ctx, branch, sha, id, true, false)
}

// ProtocolDevelopmentCheck also requires the offline handshake with the
// official server. A signed-out check supplies no model authorization.
func (c Client) ProtocolDevelopmentCheck(ctx context.Context, branch, sha string, id int64) (DevelopmentReceipt, error) {
	return c.developmentCheck(ctx, branch, sha, id, true, true)
}
func (c Client) developmentCheck(ctx context.Context, branch, sha string, id int64, full, protocol bool) (DevelopmentReceipt, error) {
	var empty DevelopmentReceipt
	if c.Binding.Provider != "github" || c.Binding.AllowComments || id <= 0 || !domain.SHA(sha) || !domain.ID(branch) {
		return empty, Denied
	}
	path := fmt.Sprintf("/actions/runs/%d", id)
	read := func() (runSummary, error) {
		var row runSummary
		if e := c.call(ctx, "GET", path, nil, &row, false); e != nil {
			return row, e
		}
		if row.ID != id || row.Path != ".github/workflows/development.yml" || row.Event != "push" || row.Branch != branch || row.Head != sha || row.Attempt <= 0 || row.Repository.Name != c.Binding.Scope || row.Source.Name != c.Binding.Scope || row.Repository.Private || row.Source.Private {
			return row, domain.ErrStale
		}
		if row.Status != "completed" {
			return row, domain.ErrWait
		}
		if row.Conclusion != "success" {
			return row, Denied
		}
		return row, nil
	}
	run, e := read()
	if e != nil {
		return empty, e
	}
	var page struct {
		Count int `json:"total_count"`
		Jobs  []struct {
			ID                       int64
			Run                      int64  `json:"run_id"`
			Attempt                  int64  `json:"run_attempt"`
			Head                     string `json:"head_sha"`
			Name, Status, Conclusion string
			Completed                time.Time `json:"completed_at"`
			Started                  time.Time `json:"started_at"`
			Steps                    []struct{ Name, Status, Conclusion string }
		}
	}
	if e = c.call(ctx, "GET", fmt.Sprintf("%s/attempts/%d/jobs?per_page=100", path, run.Attempt), nil, &page, false); e != nil {
		return empty, e
	}
	if page.Count != 1 || len(page.Jobs) != 1 {
		return empty, Denied
	}
	j := page.Jobs[0]
	if j.ID <= 0 || j.Run != id || j.Attempt != run.Attempt || j.Head != sha || j.Status != "completed" || j.Conclusion != "success" || j.Name != "verify / checks" || j.Completed.IsZero() {
		return empty, Denied
	}
	required := map[string]bool{"Bind to the invoking workflow commit": false, "Verify locked sources, compile and run the required suite": false}
	if full {
		for _, name := range []string{
			"Check SQLite and PostgreSQL contracts over verified TLS",
			"Verify AWS adapter contracts and synthesize CDK offline",
			"Check the offline operator image without a registry",
			"Compile and test the isolated Go sandbox without credentials",
			"Report worker readiness without granting a session",
		} {
			required[name] = false
		}
	}
	if protocol {
		required["Check the official offline Codex App Server without a turn"] = false
	}
	var verified []string
	var seconds *int64
	if !j.Started.IsZero() {
		if j.Completed.Before(j.Started) {
			return empty, Denied
		}
		v := int64(j.Completed.Sub(j.Started) / time.Second)
		seconds = &v
	} else if full {
		return empty, Denied
	}
	for _, s := range j.Steps {
		if seen, ok := required[s.Name]; ok {
			if seen || s.Status != "completed" || s.Conclusion != "success" {
				return empty, Denied
			}
			verified = append(verified, s.Name)
			required[s.Name] = true
		}
	}
	for _, ok := range required {
		if !ok {
			return empty, Denied
		}
	}
	latest, e := read()
	if e != nil {
		return empty, e
	}
	if latest != run {
		return empty, domain.ErrStale
	}
	return DevelopmentReceipt{Repository: c.Binding.Scope, Branch: branch, SHA: sha, Workflow: run.Path, Run: id, Attempt: run.Attempt, Job: j.ID, Completed: j.Completed, Started: j.Started, JobSeconds: seconds, VerifiedSteps: verified, URL: fmt.Sprintf("https://github.com/%s/actions/runs/%d/attempts/%d", c.Binding.Scope, id, run.Attempt), Conclusion: j.Conclusion, Proof: domain.Key("development.v2", c.Binding.Scope, run, j, verified)}, nil
}
