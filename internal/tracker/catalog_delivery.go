package tracker

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/release"
)

// This is a read-only, attempt-one workflow_dispatch contract. Never add it
// to the list of CI push suites: push-only adapter jobs skip real delivery.
var catalogDelivery = suiteContract{
	".github/workflows/minka-vercel-catalog.yml",
	[]string{"ci/catalog-release.py", "cmd/minka-catalog/check_smoke.go"},
	[]requiredJob{
		{"adapter-checks", []string{"Independent gate unit checks (no provider calls)"}},
		{"candidate-ci", []string{"Validate exact reviewed identifiers before checkout", "catalog-source (immutable reviewed source)", "catalog-go-ci (locked dependencies and independent compile)", "Install reviewed Vercel CLI in trusted runner tools path", "catalog-vercel-build (no release or runtime credentials)", "Seal exact prebuilt bytes"}},
		{"stage", []string{"Verify exact protected artifact and migration receipt before secrets", "Install reviewed CLI before requesting deployment secret", "Stage the sealed build, never promote"}},
		{"authenticated-smoke", []string{"Build the trusted offline receipt checker before loading user secrets", "Exercise exact hosted URL as two dedicated users", "Check the ordered HTTP and private access receipts against the reviewed inventory"}},
	},
}

type CatalogDeliveryReceipt struct {
	Controller                         string
	Run                                int64
	Jobs                               [4]int64
	Artifacts                          [3]int64
	Inputs, Approvals, Prebuilt, Proof string
}

func (r CatalogDeliveryReceipt) seal(f release.CatalogStageFacts) string {
	r.Proof = ""
	return domain.Key("minka.catalog.hosted.v1", r, f)
}

// Consistent rechecks a previously sealed record. Only VerifyCatalogDelivery
// performs the remote checks. No import path accepts a caller-provided seal.
func (r CatalogDeliveryReceipt) Consistent(controller string, f release.CatalogStageFacts) bool {
	if r.Controller != controller || !domain.SHA(controller) || r.Run < 1 || strconv.FormatInt(r.Run, 10) != f.Stage.Run ||
		!domain.Digest(r.Inputs) || !domain.Digest(r.Approvals) || !domain.Digest(r.Prebuilt) || r.Proof != r.seal(f) {
		return false
	}
	for _, ids := range [][]int64{r.Jobs[:], r.Artifacts[:]} {
		seen := map[int64]bool{}
		for _, id := range ids {
			if id <= 0 || seen[id] {
				return false
			}
			seen[id] = true
		}
	}
	return true
}

type dispatchRecord struct {
	suiteRun
	Actor struct {
		ID   int64
		Type string
	}
	Trigger struct {
		ID   int64
		Type string
	} `json:"triggering_actor"`
}
type environmentReview struct {
	State        string
	Environments []struct {
		ID   int64
		Name string
	}
	User struct {
		ID   int64
		Type string
	}
}

func (c Client) deliveryReviews(ctx context.Context, path string, run dispatchRecord) (string, error) {
	var history []environmentReview
	if e := c.call(ctx, "GET", path+"/approvals", nil, &history, false); e != nil {
		return "", e
	}
	if len(history) != 2 {
		return "", Denied
	}
	// No reviewer name, comment, login or raw identifier crosses this boundary.
	var pins [2]string
	var ids [2]int64
	for _, r := range history {
		if r.State != "approved" || len(r.Environments) != 1 || r.User.Type != "User" || r.User.ID < 1 ||
			r.User.ID == run.Actor.ID || r.User.ID == run.Trigger.ID {
			return "", Denied
		}
		env := r.Environments[0]
		index := 0
		switch env.Name {
		case "minka-catalog-release":
		case "minka-catalog-smoke":
			index = 1
		default:
			return "", Denied
		}
		if pins[index] != "" || env.ID < 1 {
			return "", Denied
		}
		pins[index] = domain.Key(run.ID, env.Name, env.ID, r.User.ID)
		ids[index] = env.ID
	}
	if ids[0] == ids[1] {
		return "", Denied
	}
	return domain.Key("minka.catalog.environments.v1", run.ID, pins), nil
}

type uploadedArtifact struct {
	ID           int64
	Name, Digest string
	Size         int64 `json:"size_in_bytes"`
	Expired      *bool
	Source       struct {
		ID     int64
		Repo   int64  `json:"repository_id"`
		Head   int64  `json:"head_repository_id"`
		Branch string `json:"head_branch"`
		SHA    string `json:"head_sha"`
	} `json:"workflow_run"`
}

func (c Client) deliveryArchives(ctx context.Context, path string, f release.CatalogStageFacts, out *CatalogDeliveryReceipt) error {
	var page struct {
		Count     int `json:"total_count"`
		Artifacts []uploadedArtifact
	}
	if e := c.call(ctx, "GET", path+"/artifacts?per_page=100", nil, &page, false); e != nil {
		return e
	}
	if page.Count != 3 || len(page.Artifacts) != 3 {
		return Denied
	}
	suffix := "-" + f.Stage.Run + "-1"
	var repo int64
	for _, v := range page.Artifacts {
		if v.ID < 1 || v.Size < 1 || v.Expired == nil || *v.Expired || !domain.Digest(v.Digest) ||
			v.Source.ID != out.Run || v.Source.Repo < 1 || v.Source.Head != v.Source.Repo || v.Source.Branch != IntegrationBranch ||
			v.Source.SHA != out.Controller || (repo != 0 && repo != v.Source.Repo) {
			return Denied
		}
		repo = v.Source.Repo
		switch v.Name {
		case "catalog-prebuilt" + suffix:
			out.Artifacts[0] = v.ID
			out.Prebuilt = v.Digest
		case "catalog-stage" + suffix:
			if v.Size != f.StageSize || v.Digest != f.StageArchive {
				return domain.ErrStale
			}
			out.Artifacts[1] = v.ID
		case "catalog-smoke" + suffix:
			if v.Size != f.SmokeSize || v.Digest != f.SmokeArchive {
				return domain.ErrStale
			}
			out.Artifacts[2] = v.ID
		default:
			return Denied
		}
	}
	return nil
}

// VerifyCatalogDelivery authenticates two complete, unmodified GitHub ZIPs,
// never untrusted individual JSON files. The typed inventory and local
// approvals must be rechecked by the observer before and after this read.
func (c Client) VerifyCatalogDelivery(ctx context.Context, controller string, f release.CatalogStageFacts, ciCompleted time.Time) (CatalogDeliveryReceipt, error) {
	var empty CatalogDeliveryReceipt
	if !c.PublicRead || c.Credentials != nil || c.Binding.Provider != "github" || c.Binding.Scope != IntegrationRepo || c.Binding.AllowComments ||
		!domain.SHA(controller) || !f.Valid(f.Stage.CatalogBuild, ciCompleted, c.now()) {
		return empty, Denied
	}
	id, _ := strconv.ParseInt(f.Stage.Run, 10, 64)
	path := fmt.Sprintf("/actions/runs/%d", id)
	read := func() (dispatchRecord, error) {
		var r dispatchRecord
		if e := c.call(ctx, "GET", path, nil, &r, false); e != nil {
			return r, e
		}
		if r.ID != id || r.Event != "workflow_dispatch" || r.Branch != IntegrationBranch || r.SHA != controller || r.Path != catalogDelivery.workflow ||
			r.Attempt != 1 || !r.Repository.public() || !r.Source.public() || r.Actor.ID < 1 || r.Trigger.ID < 1 ||
			r.Actor.Type != "User" || r.Trigger.Type != "User" {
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
	suite, e := c.checkJobEvidence(ctx, run.suiteRun, catalogDelivery, "catalog-delivery")
	if e != nil {
		return empty, e
	}
	out := CatalogDeliveryReceipt{Controller: controller, Run: id, Inputs: domain.Key(suite)}
	for i, j := range suite.Jobs {
		if i > 0 && j.Started.Before(suite.Jobs[i-1].Completed) {
			return empty, Denied
		}
		out.Jobs[i] = j.ID
	}
	// Job timing has one-second precision. The stage and both checks must
	// belong to this run, following the independently verified source.
	inside := func(j SuiteJob, t time.Time) bool {
		return !t.Before(j.Started) && t.Before(j.Completed.Add(time.Second))
	}
	if suite.Jobs[0].Started.Before(ciCompleted) || !inside(suite.Jobs[2], f.Stage.Verified) ||
		!inside(suite.Jobs[3], f.FirstHTTP) || !inside(suite.Jobs[3], f.Finished) {
		return empty, domain.ErrStale
	}
	out.Approvals, e = c.deliveryReviews(ctx, path, run)
	if e != nil {
		return empty, e
	}
	if e = c.deliveryArchives(ctx, path, f, &out); e != nil {
		return empty, e
	}
	last, e := read()
	if e != nil {
		return empty, e
	}
	if domain.Key(last) != domain.Key(run) {
		return empty, domain.ErrStale
	}
	out.Proof = out.seal(f)
	if !out.Consistent(controller, f) {
		return empty, Denied
	}
	return out, nil
}
