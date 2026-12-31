package awstarget

import (
	"context"

	"github.com/obahamondev/Minka/internal/domain"
)

// ReviewTargets is a projection of an unsigned request. Never accept it as
// evidence. A reviewer must also see the pinned artifact, diff, plan, prices,
// permissions, teardown and watchdog. A broker signs only after independently
// authenticating its own actor and validating those inputs.
type ReviewTargets struct {
	Purpose, Decision, Human, Witness                                 string
	Intent                                                            WriteIntent
	Controller, Ticket, Design, Reviewer, Requester, Role, SBOM, Scan string
	Revision, CostMicros, LimitMicros, Expires, StopBy                int64
	PeakTasks                                                         int
	LowMedium                                                         int
}

func (q gate) targets() (ReviewTargets, error) {
	g := q.grant
	r, w := g.Review, g.Identity
	if len(g.HumanSignature) != 0 || len(g.AttestorSignature) != 0 || r.ApprovedBy != q.council.Reviewer ||
		w.Controller != q.council.Controller || q.council.Account != q.intent.Account {
		return ReviewTargets{}, domain.ErrDenied
	}
	if err := g.checkScope(q.purpose, q.intent, q.profile, q.service); err != nil {
		return ReviewTargets{}, err
	}
	return ReviewTargets{Purpose: q.purpose, Decision: r.Decision, Human: g.subject(q.purpose), Witness: g.attestation(q.purpose),
		Intent: q.intent, Controller: w.Controller, Ticket: w.Ticket, Revision: w.Revision, Design: w.Design, Reviewer: r.ApprovedBy,
		Requester: r.RequestedBy, Role: w.Role, SBOM: w.SBOM, Scan: w.Scan, CostMicros: *r.CostMicros, LimitMicros: *r.LimitMicros,
		Expires: r.Expires, StopBy: r.StopBy, PeakTasks: r.PeakTasks}, nil
}

// InspectService returns just the immutable facts for an exact archive.
// The caller supplies an independent pin and still needs authenticated QA.
func InspectService(raw []byte, pin string) (ServiceFacts, error) {
	b, err := openService(raw, pin)
	if err != nil {
		return ServiceFacts{}, err
	}
	return b.facts, nil
}

// ReviewTargets checks local bytes and the unsigned review. It does not use
// any remote client, modify the draft, write a journal or create a signature.
func (s ServicePublication) ReviewTargets(raw, sbom []byte) (ReviewTargets, error) {
	_, _, q, e := s.prepare(raw, sbom)
	if e != nil {
		return ReviewTargets{}, e
	}
	view, err := q.targets()
	if err != nil {
		return ReviewTargets{}, err
	}
	view.LowMedium = s.Scan.LowMedium
	return view, nil
}

// ReviewTargets requires the confirmed publication plus read-only provider
// and predecessor checks. Subsequent Begin repeats them at the write fence.
func (s StagingUpdate) ReviewTargets(ctx context.Context, g DeliveryConsent) (ReviewTargets, error) {
	if err := s.ready(ctx); err != nil {
		return ReviewTargets{}, err
	}
	if s.Published.Scope != g.releaseScope() || s.Service.Plan.Artifact.SBOM != g.Identity.SBOM {
		return ReviewTargets{}, domain.ErrStale
	}
	q := s.approval(g)
	v, e := q.targets()
	if e != nil {
		return ReviewTargets{}, e
	}
	ctx, cancel := q.deadline(ctx)
	defer cancel()
	i, service, e := s.Plan(ctx, q.intent.Operation)
	if e != nil {
		return ReviewTargets{}, e
	}
	if i != q.intent || service != q.service {
		return ReviewTargets{}, domain.ErrStale
	}
	fresh, e := q.targets()
	if e != nil || fresh != v {
		return ReviewTargets{}, domain.ErrStale
	}
	fresh.LowMedium = s.Published.LowMedium
	return fresh, nil
}
