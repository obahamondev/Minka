package portable

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/catalogcheck"
	"github.com/obahamondev/Minka/internal/catalogspec"
	"github.com/obahamondev/Minka/internal/catalogwork"
	"github.com/obahamondev/Minka/internal/design"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/release"
)

const CatalogPending = "independent_checks_passed_release_pending"

// CatalogArchive is an immutable observation. It contains digests, timeline
// coordinates and usage, never a journal path, credential or deploy grant.
type CatalogArchive struct {
	CatalogCheckpoint
	Approved, Expires time.Time
}

// Valid verifies consistency on each database read. Only ReadCatalog may
// establish provenance from the two original journals and public Actions.
func (a CatalogArchive) Valid(prior Archive) bool {
	if !prior.Valid() || prior.CI == nil || prior.Model != catalogwork.Model || a.PilotProof != prior.CI.Proof ||
		a.Basis != Basis || a.Ticket != "CAT-18" || a.Revision != "v1" || a.Status != CatalogPending ||
		a.CostUSD != nil || a.CI == nil || a.Development == nil || !domain.Digest(a.Decision) || !domain.Digest(a.Manifest) {
		return false
	}
	g := PilotGate{Request: prior.Request, Manifest: prior.Manifest, SHA: prior.CI.SHA, Run: prior.CI.Run, Attempt: prior.CI.Attempt}
	r := catalogRequest{Base: a.Base, Ticket: catalogspec.TicketHash, Policy: a.Policy, Model: prior.Model, Tests: a.Tests, Pilot: g, Proof: a.PilotProof}
	if !r.valid() || a.Request != r.digest() || a.Subject != domain.Key("cat18.approve.v1", a.Request, a.Spec, a.Manifest) {
		return false
	}
	inv, e := release.ReviewCatalogSource(a.Base, a.Manifest, a.Decision, a.Candidate, a.Files, *a.CI)
	return e == nil && domain.Hash(inv) == a.ReleaseInventory && a.consistentTurns(prior.Checkpoint, prior.CI.Completed, a.CI.Completed)
}

func (a CatalogArchive) consistentTurns(prior Checkpoint, pilotCI, catalogCI time.Time) bool {
	if a.Development == nil || pilotCI.IsZero() || catalogCI.IsZero() {
		return false
	}
	d := decision{Subject: a.Subject, Manifest: a.Manifest, ID: a.Decision, Recorded: a.Approved, Expires: a.Expires}
	dev := *a.Development
	if a.Spec.Role != "spec" || a.Spec.Input != a.Request || dev.Role != "implement" || dev.Input != domain.Key("cat18.dev.v1", a.Request, d) ||
		a.Spec.Thread == dev.Thread || a.Spec.Turn == dev.Turn || a.Spec.Started.Before(pilotCI.Add(-2*time.Minute)) ||
		a.Approved.Before(a.Spec.Completed) || !a.Expires.Equal(expiry(record{Proof: a.Spec}, a.Approved)) ||
		dev.Started.Before(a.Approved) || !dev.Completed.Before(a.Expires) || catalogCI.Before(dev.Completed.Add(-2*time.Minute)) {
		return false
	}
	s := catalogState{prior: prior}
	for _, v := range []Turn{a.Spec, dev} {
		if !s.distinct(v) || !domain.Digest(v.Output) || !domain.Digest(v.Thread) || !domain.Digest(v.Turn) || !domain.Digest(v.Server) ||
			v.Tokens < 1 || v.Tokens > MaxTokens || v.Started.Unix() < 1 || v.Completed.Before(v.Started) ||
			v.Completed.After(time.Now().UTC()) || v.Completed.Sub(v.Started) > 30*time.Minute {
			return false
		}
	}
	return a.Tokens == a.Spec.Tokens+dev.Tokens && a.Tokens <= MaxTokens
}

func (a CatalogArchive) Review(prior Archive, b artifacts.Bundle) (design.Manifest, error) {
	if !a.Valid(prior) {
		return design.Manifest{}, domain.ErrCorrupt
	}
	scope := design.Scope{Workspace: "portable", Project: "catalog", Ticket: a.Ticket, Revision: a.Revision, Input: catalogspec.TicketHash, Policy: a.Request}
	m, e := design.Verify(b, scope, a.Manifest)
	if e != nil || len(b) != len(m.Files)+1 || len(b) != 11 {
		return design.Manifest{}, domain.ErrCorrupt
	}
	return m, nil
}

// ReadCatalog never starts a worker or writes a journal. Caller pins come
// from the reviewed handoff, not a payload supplied to a web endpoint.
func (x CatalogRun) ReadCatalog(ctx context.Context, prior Archive, request, manifestPin, inventoryPin string, actions Actions) (CatalogArchive, artifacts.Bundle, error) {
	var empty CatalogArchive
	if !prior.Valid() || prior.CI == nil || !domain.Digest(request) || !domain.Digest(manifestPin) || !domain.Digest(inventoryPin) ||
		!domain.SHA(actions.SHA) || actions.Run < 1 || actions.Attempt < 1 {
		return empty, nil, domain.ErrDenied
	}
	s, e := x.open(request)
	if e != nil {
		return empty, nil, e
	}
	defer s.Close()
	if domain.Key(s.prior) != domain.Key(prior.Checkpoint) || s.request.Proof != prior.CI.Proof {
		return empty, nil, domain.ErrStale
	}
	cp, e := s.inspectCatalog()
	if e != nil {
		return empty, nil, e
	}
	if cp.Status != "waiting_for_independent_ci" || cp.Manifest != manifestPin || cp.Development == nil {
		return empty, nil, domain.ErrWait
	}
	spec, m, e := s.reviewCatalog()
	if e != nil || spec.Proof != cp.Spec || m != manifestPin {
		return empty, nil, domain.ErrCorrupt
	}
	decision, e := s.approved(spec, m)
	if e != nil || decision.ID != cp.Decision {
		return empty, nil, domain.ErrStale
	}
	var fields map[string]string
	if domain.Strict(spec.Answer, &fields) != nil {
		return empty, nil, domain.ErrCorrupt
	}
	for _, field := range fields {
		if localText.MatchString(field) || domain.Sensitive([]byte(field)) {
			return empty, nil, domain.ErrDenied
		}
	}
	b, e := s.renderReview(spec.Answer)
	if e != nil {
		return empty, nil, e
	}
	// Retain the operator's exact original receipt. A valid result from
	// another attempt cannot replace the recorded pair.
	observed, e := s.read(fmt.Sprintf("catalog-%d-%d.json", actions.Run, actions.Attempt))
	var saved CatalogCheckpoint
	if e != nil || domain.Strict(observed, &saved) != nil || saved.CI == nil ||
		saved.CI.SHA != actions.SHA || saved.CI.Run != actions.Run || saved.CI.Attempt != actions.Attempt {
		return empty, nil, domain.ErrCorrupt
	}
	cp.CI, cp.Status, cp.ReleaseInventory = saved.CI, CatalogPending, inventoryPin
	canonical, e := json.MarshalIndent(cp, "", "  ")
	if e != nil || !bytes.Equal(observed, append(canonical, '\n')) {
		return empty, nil, domain.ErrStale
	}
	a := CatalogArchive{CatalogCheckpoint: cp, Approved: decision.Recorded, Expires: decision.Expires}
	if _, e = a.Review(prior, b); e != nil {
		return empty, nil, e
	}
	inv, e := s.read(fmt.Sprintf("review-%d-%d.json", actions.Run, actions.Attempt))
	if e != nil || domain.Hash(inv) != inventoryPin {
		return empty, nil, domain.ErrCorrupt
	}
	current, e := catalogcheck.Verify(ctx, cp.Base, actions.SHA, actions.Run, actions.Attempt, cp.Files)
	if e != nil {
		return empty, nil, e
	}
	if !current.Matches(cp.Base, cp.Files) || current.Proof != cp.CI.Proof {
		return empty, nil, domain.ErrStale
	}
	return a, b, nil
}
