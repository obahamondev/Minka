package console

import (
	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/design"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/portable"
)

// observedRun is only a presentation type. Each evidence class has its own
// storage and verifier. Nothing in this type can authorize execution.
type observedRun struct {
	stage *stageObservation
	portable.Journal
	CI                    *portable.Checks
	inventory, dependency string
	status                string
}

func pilotView(a portable.Archive) observedRun {
	return observedRun{Journal: a.Journal, CI: a.CI, status: a.StatusCode()}
}
func catalogView(a portable.CatalogArchive, prior portable.Archive) observedRun {
	ci := a.CI
	return observedRun{
		Journal:   portable.Journal{Checkpoint: a.Checkpoint, Model: prior.Model, Approved: a.Approved, Expires: a.Expires},
		CI:        &portable.Checks{Actions: portable.Actions{SHA: ci.SHA, Run: ci.Run, Attempt: ci.Attempt}, BuildJob: ci.BuildJob, QAJob: ci.QAJob, Proof: ci.Proof, Completed: ci.Completed},
		inventory: a.ReleaseInventory, dependency: a.PilotProof, status: a.Status,
	}
}
func (q *request) observation() (observedRun, error) {
	a, e := q.archive()
	if e != nil {
		return observedRun{}, e
	}
	switch q.t {
	case portableTicket:
		return pilotView(a), nil
	case catalogTicket:
		c, e := q.catalogArchive(a)
		if e != nil {
			return observedRun{}, e
		}
		v := catalogView(c, a)
		v.stage, e = q.readStage(c)
		if e != nil {
			return observedRun{}, e
		}
		if v.stage != nil {
			v.status = stagedCatalog
		}
		return v, nil
	}
	return observedRun{}, domain.ErrDenied
}

func (q *request) catalogPin(prior portable.Archive, data []byte) string {
	return domain.Key("console.catalog.archive.v1", q.w, q.p, catalogTicket, 1, prior.Request, prior.CI.Proof, domain.Hash(data))
}

func (q *request) catalogArchive(prior portable.Archive) (portable.CatalogArchive, error) {
	var c portable.CatalogArchive
	if q.t != catalogTicket || prior.CI == nil {
		return c, domain.ErrDenied
	}
	var pin, inventory, digest, manifest, approval string
	var data []byte
	e := q.tx.QueryRow(`SELECT i.request,i.inventory,i.observed,i.digest,d.digest,r.approval
        FROM catalog_imports i JOIN designs d USING(workspace,project,ticket,revision)
        JOIN admissions a USING(workspace,project,ticket,revision)
        JOIN revisions r USING(workspace,project,ticket,revision)
        WHERE i.workspace=? AND i.project=? AND i.ticket=? AND i.revision=1 AND i.pilot=?
          AND a.status=? AND a.run_id IS NULL`, q.w, q.p, q.t, portableTicket, portable.CatalogPending).
		Scan(&pin, &inventory, &data, &digest, &manifest, &approval)
	if e != nil {
		return c, e
	}
	if q.catalogPin(prior, data) != digest || domain.Strict(data, &c) != nil || !c.Valid(prior) ||
		c.Manifest != manifest || c.Decision != approval || c.Request != pin || c.ReleaseInventory != inventory {
		return portable.CatalogArchive{}, domain.ErrCorrupt
	}
	return c, nil
}

// Each reader authenticates the original manifest in its own namespace.
func (q *request) verifyObservedDesign(prior portable.Archive, b artifacts.Bundle, digest string) (design.Manifest, error) {
	if q.t == portableTicket && prior.Manifest == digest {
		return prior.Review(b)
	}
	if q.t == catalogTicket {
		c, e := q.catalogArchive(prior)
		if e == nil && c.Manifest == digest {
			return c.Review(prior, b)
		}
	}
	return design.Manifest{}, errScope
}
