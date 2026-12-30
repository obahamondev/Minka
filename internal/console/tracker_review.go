package console

import (
	"database/sql"
	"errors"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/tracker"
)

// The original provider body is not available here. A material request
// must supply a complete, locally authored replacement and the change pin.
type trackerIntent struct {
	ID    string `json:"change_id"`
	Draft Draft  `json:"draft"`
}
type trackerImpact struct {
	ID                string            `json:"change_id"`
	Sequence          int64             `json:"sequence"`
	Provider          string            `json:"provider"`
	Number            string            `json:"number"`
	Source            sourceObservation `json:"source"`
	DependenciesClear bool              `json:"dependencies_clear"`
	Before            Draft             `json:"before"`
}

func (v trackerImpact) evidence(t Ticket) importedObservation {
	r := *t.Issue
	r.DependenciesClear = v.DependenciesClear
	return importedObservation{Source: v.Source, Issue: r}
}

// Revalidate the original actor's saved connection, newest observation,
// exact source policy and change history. There is no provider request,
// credential resolution or assumption of the author's identity.
func (q *request) trackerReview(t Ticket, p Plan) (trackerGrant, trackerSummary, *trackerImpact, error) {
	var s trackerSummary
	g, ok := q.registeredGrant(p, t.Creator)
	if !ok || !g.active(q.now) || t.Issue == nil || !q.c.bindings.available(g.Read) {
		return g, s, nil, nil
	}
	var data, connection []byte
	var attempt, changeID, revision string
	var sequence, modified int64
	err := q.tx.QueryRow(`SELECT i.summary,c.receipt,r.attempt,x.id,x.observed,x.sequence,x.modified
 FROM tracker_items i
 JOIN tracker_polls r USING(workspace,project,version,actor,pin)
 JOIN connections c USING(workspace,project,version,actor,pin,probe)
 JOIN tracker_changes x ON x.workspace=i.workspace AND x.project=i.project AND x.pin=i.pin
 JOIN issue_deliveries d ON d.workspace=x.workspace AND d.project=x.project AND d.ticket=x.ticket AND d.revision=1 AND d.pin=x.pin
 WHERE i.workspace=? AND i.project=? AND i.actor=? AND i.version=? AND i.pin=? AND i.native=?
 AND x.ticket=? AND x.revision=? AND x.base=? AND d.status IN ('verified','read_import')
 AND c.status='verified' AND c.expires>? AND r.status='synced' AND r.updated>? AND r.updated<=?
 ORDER BY x.sequence DESC LIMIT 1`, q.w, q.p, t.Creator, p.Version, g.pin(), t.Issue.ID,
		t.Scope.Ticket, t.Scope.Revision, t.Digest, q.now, q.now-previewLifetime, q.now).Scan(&data, &connection, &attempt, &changeID, &revision, &sequence, &modified)
	if errors.Is(err, sql.ErrNoRows) {
		return g, s, nil, nil
	}
	if err != nil {
		return g, s, nil, err
	}
	var pin tracker.Connection
	if domain.Strict(connection, &pin) != nil || !verified(p, g, pin) || domain.Strict(data, &s) != nil || !s.valid(g) || s.ID != t.Issue.ID || s.Ticket != t.Scope.Ticket {
		return g, s, nil, domain.ErrCorrupt
	}
	if s.Seen != attempt || s.Change == nil || s.State == "closed" || s.Number != t.Issue.Number || s.URL != t.Issue.URL {
		return g, s, nil, nil
	}
	if s.Change.ID != changeID || s.Change.Sequence != sequence || s.Change.Base != t.Digest || s.Revision != revision ||
		changeID != domain.Key("tracker.change.v1", q.w, q.p, g.pin(), t.Digest, revision, modified) {
		return g, s, nil, domain.ErrCorrupt
	}
	v := trackerImpact{ID: changeID, Sequence: sequence, Provider: g.Provider, Number: s.Number, DependenciesClear: s.DependenciesClear,
		Source: sourceObservation{Change: changeID, State: s.State, Revision: revision, Updated: time.Unix(0, modified).Unix()}, Before: t.Draft}
	return g, s, &v, nil
}

func (q *request) applyChange(t Ticket, p Plan, rev int64, prop proposal, approval string) error {
	if prop.Tracker == nil {
		return q.addRevision(p, rev, *prop.Next, approval)
	}
	g, s, impact, err := q.trackerReview(t, p)
	if err != nil {
		return err
	}
	if impact == nil || domain.Key(impact) != domain.Key(prop.Tracker) || rev != t.Scope.Revision+1 {
		return domain.ErrStale
	}
	if err = q.revision(p, rev, *prop.Next, approval, "pending"); err != nil {
		return err
	}
	return q.saveObservation(p, g, s, impact.evidence(t), rev)
}

// Existing observations cannot be cleared by removing the grant. A new
// project revision must follow review even if the actor later disconnects.
func (q *request) needsSourceReview(t Ticket, p Plan) (bool, error) {
	if p.Config.Tracker == "local" {
		return false, nil
	}
	var pending bool
	err := q.tx.QueryRow("SELECT EXISTS(SELECT 1 FROM tracker_changes WHERE workspace=? AND project=? AND ticket=? AND revision=? AND base=?)", q.w, q.p, q.t, t.Scope.Revision, t.Digest).Scan(&pending)
	return pending, err
}
