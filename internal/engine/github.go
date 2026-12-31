package engine

import (
	"context"
	"errors"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/pilot"
	"github.com/obahamondev/Minka/internal/store"
	"github.com/obahamondev/Minka/internal/tracker"
)

// GitHubChecks handles deterministic inspections in an operator-composed
// workflow. A later signal can only queue a new independent inspection.
type GitHubChecks struct {
	Grants interface {
		MergeWindow(context.Context, store.Lease) (store.Window, error)
	}
	Client tracker.Client
	Pull   int
	Policy tracker.ReviewPolicy
	Next   Executor
}

func (g GitHubChecks) Execute(ctx context.Context, s *Step) error {
	if s.Node.ID != "ci" && s.Node.ID != "post_merge_ci" && s.Node.ID != "merge" {
		if g.Next == nil {
			return domain.ErrDenied
		}
		return g.Next.Execute(ctx, s)
	}
	b, e := g.Client.Source()
	if e != nil || b.Provider != "github" || b.Project != s.Run.Profile.Project || b.AllowComments || s.Node.ID == "merge" && s.Node.Kind != "broker" || s.Node.ID != "merge" && s.Node.Kind != "check" || s.Run.Workflow.Mode != "preview" && s.Run.Workflow.Mode != "production" {
		return domain.ErrDenied
	}
	watch := store.Watch{Binding: b.ID, Scope: domain.Key(b)}
	if s.Node.ID == "merge" {
		// A protected, human-performed merge is an external fact. This
		// executor has no permission or API to mutate the repository.
		if g.Grants == nil {
			return domain.ErrDenied
		}
		var prior tracker.PullEvidence
		var number int
		if s.Inputs["ci"].Decode("pull.json", &number) != nil || number <= 0 || g.Pull != 0 && g.Pull != number {
			return domain.ErrStale
		}
		g.Pull = number
		var candidate pilot.Candidate
		if s.Inputs["ci"].Decode("review-checks.json", &prior) != nil || s.Inputs["implement"].Decode("candidate.json", &candidate) != nil || prior.Head != candidate.Head || prior.Base != candidate.Base || candidate.Base != s.Run.Profile.Base {
			return domain.ErrCorrupt
		}
		window, err := g.Grants.MergeWindow(ctx, s.Lease)
		if err != nil {
			return err
		}
		watch.Head, watch.Pull = prior.Head, g.Pull
		proof, err := g.Client.Merged(ctx, g.Pull, s.Run.Records["spec"].Output, prior, g.Policy, window)
		if err == nil {
			if _, err = g.Grants.MergeWindow(ctx, s.Lease); err != nil {
				return err
			}
			s.Output["release.sha"] = []byte(proof.Final)
			return s.Output.JSON("merge-proof.json", proof)
		}
		e = err
	} else if s.Node.ID == "ci" {
		var candidate pilot.Candidate
		if e = s.Inputs["implement"].Decode("candidate.json", &candidate); e != nil || candidate.Base != s.Run.Profile.Base || !domain.SHA(candidate.Head) {
			return domain.ErrCorrupt
		}
		watch.Head, watch.Pull = candidate.Head, g.Pull
		if g.Pull == 0 {
			number, err := g.Client.FindPull(ctx, candidate.Head, candidate.Base, g.Policy.Base)
			if err != nil {
				return githubPending(s, watch, err)
			}
			g.Pull, watch.Pull = number, number
		}
		review, err := g.Client.Pull(ctx, g.Pull, candidate.Head, s.Run.Records["spec"].Output, g.Policy)
		if err == nil {
			if review.Base != s.Run.Profile.Base {
				return domain.ErrStale
			}
			if err = s.Output.JSON("pull.json", g.Pull); err != nil {
				return err
			}
			if err = s.Output.JSON("review-checks.json", review); err != nil {
				return err
			}
			return s.Output.JSON("checks.json", review.Checks)
		}
		e = err
	} else {
		watch.Head = string(s.Inputs["merge"]["release.sha"])
		if !domain.SHA(watch.Head) {
			return domain.ErrCorrupt
		}
		var proof tracker.MergeProof
		if s.Inputs["merge"].Decode("merge-proof.json", &proof) != nil || proof.Final != watch.Head || proof.Base != s.Run.Profile.Base || proof.Gate != s.Run.Records["ci_merge_gate"].Output || !domain.Digest(proof.Gate) || !domain.Digest(proof.Subject) || !domain.SHA(proof.Tree) || !domain.SHA(proof.Head) {
			return domain.ErrCorrupt
		}
		checks, err := g.Client.Checks(ctx, watch.Head, g.Policy.Checks)
		if err == nil {
			for _, check := range checks {
				if check.At < proof.Merged || check.At > time.Now().Unix() {
					return domain.ErrStale
				}
			}
			if err = g.Client.ProtectedTip(ctx, g.Policy.Base, watch.Head); err != nil {
				return err
			}
		}
		if err == nil {
			return s.Output.JSON("checks.json", checks)
		}
		e = err
	}
	return githubPending(s, watch, e)
}

// Only an infrastructure error qualifies for one bounded retry. A completed
// red check must not consume another provider turn or be retried as an outage.
func githubPending(s *Step, watch store.Watch, e error) error {
	var throttle tracker.RetryAfter
	if errors.Is(e, tracker.Transient) || errors.As(e, &throttle) {
		s.Result = store.Outcome{Action: "retry", Reason: "github_unavailable", BackoffSeconds: int64(throttle.Delay / time.Second)}
		return s.Output.JSON("inspection.json", struct {
			SHA, Class string
			Delay      int64
		}{watch.Head, s.Result.Reason, s.Result.BackoffSeconds})
	}
	if errors.Is(e, domain.ErrWait) {
		s.Result = store.Outcome{Action: "event", Reason: "source_signal", Watch: &watch}
		return nil
	}
	return e
}
