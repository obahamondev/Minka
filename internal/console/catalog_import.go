package console

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/obahamondev/Minka"
	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/catalogspec"
	"github.com/obahamondev/Minka/internal/catalogwork"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/phase"
	"github.com/obahamondev/Minka/internal/portable"
	"github.com/obahamondev/Minka/internal/workflow"
)

// CatalogImport requires both original protected journals. There is no web
// endpoint or packet import for this second ticket.
type CatalogImport struct {
	Stage *CatalogStageInput
	PilotTarget
	PilotState, State, Request, Manifest, Inventory, ControllerSHA string
	PilotTicket                                                    []byte
	Actions                                                        portable.Actions
}

func (s *Store) ImportCatalog(ctx context.Context, in CatalogImport) (map[string]any, error) {
	if !in.Stage.valid() || in.Pin() == "" || !domain.Digest(in.Manifest) || !domain.Digest(in.Inventory) || !domain.Digest(in.Request) ||
		!domain.SHA(in.ControllerSHA) || domain.Hash(in.PilotTicket) != portable.TicketHash ||
		!domain.SHA(in.Actions.SHA) || in.Actions.Run < 1 || in.Actions.Attempt < 1 ||
		in.PilotState == in.State || !private(in.PilotState, true) || !private(in.State, true) {
		return nil, domain.ErrInvalid
	}
	g, e := workflow.Parse(minka.PreviewWorkflow())
	if e != nil || g.Mode != "preview" {
		return nil, domain.ErrDenied
	}
	srv := &Server{s: s, graph: g}
	authorize := func(tx *sql.Tx) (*request, Plan, portable.Archive, error) {
		var prior portable.Archive
		q, p, e := in.PilotTarget.authorize(srv, tx)
		if e != nil {
			return nil, Plan{}, prior, e
		}
		if p.Config.Model != catalogwork.Model || p.Config.Base != in.ControllerSHA || p.Config.Build != "go" || p.Config.Target != "vercel" {
			return nil, Plan{}, prior, domain.ErrStale
		}
		// The original observation remains bound to its own plan revision.
		old, _, e := q.current(1)
		if e != nil || old.Creator != in.Owner {
			return nil, Plan{}, prior, domain.ErrWait
		}
		prior, e = q.archive()
		if e != nil {
			return nil, Plan{}, prior, e
		}
		if prior.CI == nil || prior.Model != p.Config.Model {
			return nil, Plan{}, prior, domain.ErrWait
		}
		if _, _, e = q.portableDesign(old, prior.Manifest); e != nil {
			return nil, Plan{}, prior, e
		}
		q.t = catalogTicket
		return q, p, prior, nil
	}
	var prior portable.Archive
	if e = s.write(ctx, func(tx *sql.Tx) error {
		_, _, a, e := authorize(tx)
		prior = a
		return e
	}); e != nil {
		return nil, e
	}
	// No database lock is held over public Actions reads.
	run := portable.CatalogRun{Pilot: portable.Run{State: in.PilotState, Ticket: in.PilotTicket}, State: in.State, ControllerSHA: in.ControllerSHA}
	a, b, e := run.ReadCatalog(ctx, prior, in.Request, in.Manifest, in.Inventory, in.Actions)
	if e != nil {
		return nil, e
	}
	draft, e := catalogDraft(b)
	if e != nil {
		return nil, e
	}
	delivery, e := verifyStage(ctx, in.Stage, a, s.now())
	if e != nil {
		return nil, e
	}
	var view observedRun
	var changed bool
	e = s.write(ctx, func(tx *sql.Tx) error {
		q, p, again, e := authorize(tx)
		if e != nil {
			return e
		}
		if domain.Key(prior) != domain.Key(again) {
			return domain.ErrStale
		}
		changed, e = q.storeCatalog(p, prior, a, draft, b)
		if e != nil {
			return e
		}
		added, e := q.recordStage(a, delivery)
		if e != nil {
			return e
		}
		changed = changed || added
		view, e = q.observation()
		return e
	})
	if e != nil {
		return nil, e
	}
	return observationReceipt(in.PilotTarget, view, changed), nil
}

func catalogDraft(b artifacts.Bundle) (Draft, error) {
	var item domain.Item
	var design phase.Design
	if domain.Strict(catalogspec.Ticket(), &item) != nil || b.Decode("architecture.json", &design) != nil || len(design.Criteria) != 18 {
		return Draft{}, domain.ErrCorrupt
	}
	d := Draft{Title: item.Title, Context: item.Body, Requirements: design.Interfaces}
	for _, ac := range design.Criteria {
		d.Criteria = append(d.Criteria, fmt.Sprintf("%s · %s · %s", ac.ID, ac.Input, ac.Expected))
	}
	if !d.valid() {
		return Draft{}, domain.ErrCorrupt
	}
	return d, nil
}

// There is no update path for the accepted CI pair or the source digest.
func (q *request) storeCatalog(p Plan, prior portable.Archive, a portable.CatalogArchive, d Draft, b artifacts.Bundle) (bool, error) {
	if q.t != catalogTicket || !d.valid() || a.Base != p.Config.Base {
		return false, domain.ErrDenied
	}
	if _, e := a.Review(prior, b); e != nil {
		return false, e
	}
	data, e := json.Marshal(a)
	if e != nil || len(data) > portable.MaxTransferBytes || domain.Sensitive(data) {
		return false, domain.ErrCorrupt
	}
	digest := q.catalogPin(prior, data)
	saved, e := q.catalogArchive(prior)
	if e == nil {
		t, oldPlan, e := q.current(1)
		if e != nil || oldPlan.Digest != p.Digest || t.Creator != q.who.User.ID || domain.Key(t.Draft) != domain.Key(d) || domain.Key(saved) != domain.Key(a) {
			return false, domain.ErrConflict
		}
		_, _, e = q.portableDesign(t, a.Manifest)
		return false, e
	}
	if !errors.Is(e, sql.ErrNoRows) {
		return false, e
	}
	raw, e := json.Marshal(b)
	if e != nil || len(raw) > 1536<<10 {
		return false, domain.ErrBudget
	}
	if _, e = q.tx.Exec("INSERT INTO tickets VALUES(?,?,?,?,?,?,1,?)", q.w, q.p, q.t, q.who.User.ID, p.Version, a.Request, q.now); e != nil {
		return false, domain.ErrConflict
	}
	if e = q.revision(p, 1, d, a.Decision, a.Status); e != nil {
		return false, e
	}
	if _, e = q.tx.Exec("INSERT INTO designs VALUES(?,?,?,1,?,?,?,?)", q.w, q.p, q.t, a.Manifest, raw, q.who.User.ID, q.now); e != nil {
		return false, e
	}
	if _, e = q.tx.Exec("INSERT INTO catalog_imports VALUES(?,?,?,1,?,?,?,?,?)", q.w, q.p, q.t, portableTicket, a.Request, a.ReleaseInventory, data, digest); e != nil {
		return false, domain.ErrConflict
	}
	for _, event := range [][4]string{
		{"catalog_dependency_verified", "intake", "verified", a.PilotProof},
		{"portable_spec_observed", "spec", "succeeded", a.Manifest},
		{"portable_spec_approved", "spec", "approved", a.Decision},
		{"portable_candidate_observed", "implement", "succeeded", a.Candidate},
		{"portable_build_verified", "build", "verified", a.CI.Proof},
		{"portable_qa_verified", "qa_review", "verified", a.CI.Proof},
		{"catalog_inventory_recorded", "deploy", "release_pending", a.ReleaseInventory},
	} {
		if e = q.emit(1, event[0], event[1], event[2], event[3]); e != nil {
			return false, e
		}
	}
	return true, audit(q.tx, q.who.User.ID, "operator_catalog_import", domain.Key(q.w, q.p, q.t, 1), digest, q.now)
}
