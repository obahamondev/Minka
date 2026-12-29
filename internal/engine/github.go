package engine

import (
	"context"
	"errors"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/pilot"
	"github.com/obahamondev/Minka/internal/store"
	"github.com/obahamondev/Minka/internal/tracker"
)

// GitHubChecks handles deterministic inspections in an operator-composed
// workflow. A later signal can only queue a new independent inspection.
type GitHubChecks struct {
	Client tracker.Client
	Pull   int
	Policy tracker.ReviewPolicy
	Next   Executor
}

func (g GitHubChecks) Execute(ctx context.Context, s *Step) error {
	if s.Node.ID != "ci" && s.Node.ID != "post_merge_ci" {
		if g.Next == nil {
			return domain.ErrDenied
		}
		return g.Next.Execute(ctx, s)
	}
	b, e := g.Client.Source()
	if e != nil || b.Provider != "github" || b.Project != s.Run.Profile.Project || b.AllowComments || s.Node.Kind != "check" || s.Run.Workflow.Mode != "preview" && s.Run.Workflow.Mode != "production" {
		return domain.ErrDenied
	}
	watch := store.Watch{Binding: b.ID, Scope: domain.Key(b)}
	if s.Node.ID == "ci" {
		var candidate pilot.Candidate
		if e = s.Inputs["implement"].Decode("candidate.json", &candidate); e != nil || candidate.Base != s.Run.Profile.Base || !domain.SHA(candidate.Head) {
			return domain.ErrCorrupt
		}
		watch.Head, watch.Pull = candidate.Head, g.Pull
		review, err := g.Client.Pull(ctx, g.Pull, candidate.Head, s.Run.Records["spec"].Output, g.Policy)
		if err == nil {
			if review.Base != s.Run.Profile.Base {
				return domain.ErrStale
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
		checks, err := g.Client.Checks(ctx, watch.Head, g.Policy.Checks)
		if err == nil {
			return s.Output.JSON("checks.json", checks)
		}
		e = err
	}
	if errors.Is(e, domain.ErrWait) {
		s.Result = store.Outcome{Action: "event", Reason: "source_signal", Watch: &watch}
		return nil
	}
	return e
}
