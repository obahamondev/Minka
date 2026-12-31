package tracker

import (
	"context"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/release"
	"strconv"
	"time"
)

// RequiredCheck binds a name to the trusted GitHub App identity. An
// untrusted status with the same name cannot satisfy a protected check.
type RequiredCheck struct {
	Name  string
	AppID int64
}
type ReviewPolicy struct {
	Base      string
	Reviewers []int64
	Checks    []RequiredCheck
	Mergers   []int64 `json:",omitempty"`
}
type PullEvidence struct {
	Head, Base, ReviewDigest, Subject string
	Checks                            []release.Check
}

func (c Client) Checks(ctx context.Context, sha string, required []RequiredCheck) ([]release.Check, error) {
	if c.Binding.Provider != "github" || !domain.SHA(sha) || len(required) == 0 {
		return nil, Denied
	}
	var result struct {
		Total int `json:"total_count"`
		Runs  []struct {
			ID                       int64
			Name, Status, Conclusion string
			SHA                      string    `json:"head_sha"`
			Completed                time.Time `json:"completed_at"`
			App                      struct{ ID int64 }
		} `json:"check_runs"`
	}
	if e := c.call(ctx, "GET", "/commits/"+sha+"/check-runs?filter=latest&per_page=100", nil, &result, false); e != nil {
		return nil, e
	}
	if result.Total != len(result.Runs) || result.Total >= 100 {
		return nil, domain.ErrWait
	}
	var checks []release.Check
	seen := map[string]bool{}
	for _, requiredCheck := range required {
		if requiredCheck.Name == "" || requiredCheck.AppID <= 0 || seen[requiredCheck.Name] {
			return nil, Denied
		}
		found := false
		for _, r := range result.Runs {
			if r.Name != requiredCheck.Name || r.App.ID != requiredCheck.AppID {
				continue
			}
			if r.SHA != sha || r.ID <= 0 || found {
				return nil, domain.ErrStale
			}
			if r.Status != "completed" {
				return nil, domain.ErrWait
			}
			if r.Conclusion != "success" || r.Completed.IsZero() {
				return nil, Denied
			}
			found = true
			seen[r.Name] = true
			checks = append(checks, release.Check{ID: "github:" + strconv.FormatInt(r.ID, 10), Source: sha, Status: "passed", At: r.Completed.Unix(), Proof: domain.Key(c.Binding.ID, r)})
		}
		if !found {
			return nil, domain.ErrWait
		}
	}
	return checks, nil
}

func (c Client) reviewChecks(ctx context.Context, path string, author int64, sha string, p ReviewPolicy) ([]release.Check, string, error) {
	if author <= 0 || len(p.Reviewers) == 0 {
		return nil, "", Denied
	}
	type review struct {
		ID     int64
		User   struct{ ID int64 }
		State  string
		Commit string `json:"commit_id"`
	}
	readReviews := func() ([]review, error) {
		var list []review
		if err := c.call(ctx, "GET", path+"/reviews?per_page=100", nil, &list, false); err != nil {
			return nil, err
		}
		if len(list) >= 100 {
			return nil, domain.ErrWait
		}
		return list, nil
	}
	reviews, e := readReviews()
	if e != nil {
		return nil, "", e
	}
	seen := map[int64]bool{}
	for _, required := range p.Reviewers {
		if required <= 0 || required == author || seen[required] {
			return nil, "", Denied
		}
		seen[required] = true
		approved := false
		for _, review := range reviews {
			if review.User.ID == required && review.State != "COMMENTED" && review.State != "PENDING" {
				approved = review.State == "APPROVED" && review.Commit == sha && review.ID > 0
			}
		}
		if !approved {
			return nil, "", domain.ErrWait
		}
	}
	checks, e := c.Checks(ctx, sha, p.Checks)
	if e != nil {
		return nil, "", e
	}
	updated, e := readReviews()
	if e != nil {
		return nil, "", e
	}
	if domain.Key(updated) != domain.Key(reviews) {
		return nil, "", domain.ErrStale
	}

	return checks, domain.Key(reviews), nil
}

// Pull re-reads the actual head after checking the latest review from
// every required reviewer. It supplies evidence only, never merges.
func (c Client) Pull(ctx context.Context, n int, sha, spec string, p ReviewPolicy) (PullEvidence, error) {
	var out PullEvidence
	if c.Binding.Provider != "github" || n <= 0 || !domain.SHA(sha) || !domain.Digest(spec) || len(p.Reviewers) == 0 || !domain.ID(p.Base) {
		return out, Denied
	}
	path := "/pulls/" + strconv.Itoa(n)
	type ref struct {
		SHA, Ref string
		Repo     struct {
			Full string `json:"full_name"`
		}
	}
	type pull struct {
		State         string
		Draft, Merged bool
		Head, Base    ref
		User          struct{ ID int64 }
	}
	read := func() (pull, error) {
		var pr pull
		if e := c.call(ctx, "GET", path, nil, &pr, false); e != nil {
			return pr, e
		}
		if pr.State != "open" || pr.Draft || pr.Merged || pr.Head.SHA != sha || pr.Base.Ref != p.Base || !domain.SHA(pr.Base.SHA) || pr.Base.Repo.Full != c.Binding.Scope || pr.Head.Repo.Full != c.Binding.Scope || pr.User.ID == 0 {
			return pr, domain.ErrStale
		}
		return pr, nil
	}
	pr, e := read()
	if e != nil {
		return out, e
	}
	checks, reviews, e := c.reviewChecks(ctx, path, pr.User.ID, sha, p)
	if e != nil {
		return out, e
	}
	again, e := read()
	if e != nil {
		return out, e
	}
	if again != pr {
		return out, domain.ErrStale
	}
	out = PullEvidence{Head: sha, Base: pr.Base.SHA, Checks: checks, ReviewDigest: reviews}
	out.Subject = domain.Key(c.Binding.Scope, n, p, spec, out)
	return out, nil
}
