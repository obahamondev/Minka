package awstarget

import (
	"context"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/release"
)

// WriteIntent identifies one provider call. The caller cannot reuse a local
// release, a QA task, an ECR write or an earlier slot change as an ECS permit.
type WriteIntent struct {
	Action, Operation, Account, Region, Resource string
	Candidate, Digest, Artifact, Destination     string
	PreviousRevision, PreviousDigest             string
}

func (i WriteIntent) Subject() string { return domain.Key("minka.aws.write.v1", i) }

// WriteReview is installed by the protected release broker. Never read this
// from a ticket, agent output, the local CLI or the offline review ZIP.
// Consume must recheck the authenticated operator decision, evidence, spend
// reservation and fencing lease and atomically consume this operation once.
// Returning a digest alone cannot authenticate an approver.
type WriteReview struct {
	Intent                                             WriteIntent
	Ticket, Design, CheckDigest, Template, AccountDiff string
	IAMEvidence, NetworkEvidence, Quote, Scan, Cleanup string
	RequestedBy, ApprovedBy                            string
	CostMicros, LimitMicros                            *int64
	ApprovedAt, Expires, ScanExpires, QuoteExpires     int64
	// A budget notification is asynchronous. A protected watchdog must
	// already own the cleanup deadline before Consume can succeed.
	StopBy    int64
	PeakTasks int
	Watchdog  string
	Decision  string
	Consume   func(context.Context, string, string) error
}

func (r WriteReview) Subject() string {
	return domain.Key("minka.aws.reviewed-write.v1", r.Intent, r.Ticket, r.Design, r.CheckDigest, r.Template,
		r.AccountDiff, r.IAMEvidence, r.NetworkEvidence, r.Quote, r.Scan, r.Cleanup, r.RequestedBy, r.ApprovedBy,
		r.CostMicros, r.LimitMicros, r.ApprovedAt, r.Expires, r.ScanExpires, r.QuoteExpires, r.StopBy, r.PeakTasks, r.Watchdog)
}

func (r *WriteReview) validFor(i WriteIntent, p *release.Profile) error {
	if r == nil || r.Intent != i || !domain.Digest(i.Operation) || !domain.SHA(i.Candidate) ||
		!domain.Digest(i.Digest) || !domain.Digest(i.Artifact) || !domain.Digest(i.Destination) ||
		!accountID.MatchString(i.Account) || !regionID.MatchString(i.Region) || i.Resource == "" ||
		!logPrefix.MatchString(r.Ticket) || !domain.ID(r.RequestedBy) || !domain.ID(r.ApprovedBy) ||
		r.ApprovedBy == r.RequestedBy || r.ApprovedBy == "fixture" || r.CheckDigest == i.Digest ||
		!domain.Digest(r.Decision) || r.Decision != r.Subject() {
		return domain.ErrDenied
	}
	for _, v := range []string{r.Design, r.CheckDigest, r.Template, r.AccountDiff, r.IAMEvidence, r.NetworkEvidence, r.Quote, r.Scan, r.Cleanup, r.Watchdog} {
		if !domain.Digest(v) {
			return domain.ErrDenied
		}
	}
	if r.PeakTasks != 2 || r.StopBy < r.Expires || r.StopBy > r.ApprovedAt+900 || r.StopBy > r.QuoteExpires ||
		r.CostMicros == nil || r.LimitMicros == nil || *r.CostMicros < 0 || *r.CostMicros > *r.LimitMicros {
		return domain.ErrBudget
	}
	switch i.Action {
	case "ecr:PutImage":
		if p != nil || i.PreviousRevision != "" || i.PreviousDigest != "" {
			return domain.ErrDenied
		}
	case "ecs:UpdateService", "ecs:Rollback":
		if p == nil || p.Target != "ecs-fargate" || !domain.Digest(i.PreviousDigest) || i.PreviousDigest == i.Digest ||
			i.PreviousRevision == "" || p.CostMicros == nil || p.CapMicros == nil || *p.CostMicros != *r.CostMicros || *p.CapMicros != *r.LimitMicros ||
			(i.Action == "ecs:Rollback" && (!p.PermitRollback || !p.SchemaCompatible)) {
			return domain.ErrDenied
		}
	default:
		return domain.ErrDenied
	}
	return nil
}

func (r *WriteReview) current() bool {
	now := time.Now().Unix()
	return r.ApprovedAt > 0 && r.ApprovedAt <= now && r.Expires > now && r.Expires <= r.ApprovedAt+900 &&
		r.Expires <= r.ScanExpires && r.Expires <= r.QuoteExpires
}
func (r *WriteReview) consume(ctx context.Context, i WriteIntent, p *release.Profile) error {
	if r == nil || r.Consume == nil {
		return domain.ErrDenied
	}
	if e := r.validFor(i, p); e != nil {
		return e
	}
	if !r.current() {
		return domain.ErrStale
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	intent, decision := i.Subject(), r.Decision
	if err := r.Consume(ctx, intent, decision); err != nil {
		return err
	}
	if !r.current() || r.Decision != decision || r.Subject() != decision {
		return domain.ErrStale
	}
	return ctx.Err()
}

func (r Registry) intent() WriteIntent {
	return WriteIntent{Action: "ecr:PutImage", Operation: r.Operation, Account: r.Account, Region: r.Client.Options().Region, Resource: r.URI,
		Candidate: r.FinalSHA, Digest: r.Expected.Digest, Artifact: domain.Key(r.Expected),
		Destination: domain.Key(r.Repository, "minka-"+r.Operation[7:], r.BuildProfile, r.Required)}
}
