package console

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/tracker"
)

// An imported issue is a selected read snapshot, never a create receipt.
// It persists only a safe provider identity and the exact observation.
// The draft is authored by the operator. Remote descriptions stay outside
// the admission, the prompt and the audit log.
type sourceObservation struct {
	Change   string `json:"change_id,omitempty"`
	Revision string `json:"observed_revision"`
	State    string `json:"state"`
	Updated  int64  `json:"updated"`
}
type importedObservation struct {
	Source sourceObservation    `json:"source"`
	Issue  tracker.IssueReceipt `json:"issue"`
}

func (r importedObservation) marker(t Ticket, p Plan, grant string) string {
	return domain.Key("console.import.receipt.v1", t.Scope, t.Creator, t.Digest, p.Digest, grant, r)
}
func (r importedObservation) valid(t Ticket, p Plan, grant, marker string) bool {
	return (t.Scope.Revision == 1 && r.Source.Change == "" || t.Scope.Revision > 1 && domain.Digest(r.Source.Change)) && domain.Digest(grant) && r.Issue.ValidFor(p.Config.Tracker, p.Config.Scope) &&
		domain.Digest(r.Source.Revision) && r.Source.Updated >= 0 &&
		(r.Source.State == "ready" || r.Source.State == "open" || r.Source.State == "unknown") &&
		r.marker(t, p, grant) == marker
}

type importInput struct {
	Version  int64  `json:"expected_version"`
	Probe    string `json:"probe_id"`
	Sync     string `json:"sync_id"`
	ID       string `json:"id"`
	Revision string `json:"observed_revision"`
	Draft    Draft  `json:"draft"`
	Preview  string `json:"preview_digest"`
	Accepted bool   `json:"accepted"`
}

// Select only a record actually observed on the last successful page under
// this still-current connection. An older cached row is not sufficient.
func (q *request) importSource(p Plan, g trackerGrant, v importInput) (trackerSummary, int64, error) {
	var s trackerSummary
	var raw []byte
	var observed int64
	err := q.tx.QueryRow(`SELECT i.summary,r.updated FROM tracker_items i
 JOIN tracker_polls r USING(workspace,project,version,actor,pin)
 WHERE i.workspace=? AND i.project=? AND i.version=? AND i.actor=? AND i.pin=? AND i.native=?
 AND r.probe=? AND r.attempt=? AND r.status='synced' AND r.updated>? AND r.updated<=?`,
		q.w, q.p, p.Version, g.Actor, g.pin(), v.ID, v.Probe, v.Sync, q.now-previewLifetime, q.now).Scan(&raw, &observed)
	if errors.Is(err, sql.ErrNoRows) {
		return s, 0, domain.ErrStale
	}
	if err != nil {
		return s, 0, err
	}
	if domain.Strict(raw, &s) != nil || !s.valid(g) || s.ID != v.ID {
		return s, 0, domain.ErrCorrupt
	}
	if c := q.readCheck; c != nil && s.Ticket == c.ticket && s.Seen == v.Sync && s.Revision == v.Revision {
		c.duplicate = true
		return s, 0, domain.ErrConflict
	}
	if s.Ticket != "" || s.Seen != v.Sync || s.Revision != v.Revision {
		return s, 0, domain.ErrStale
	}
	if s.State == "closed" {
		return s, 0, domain.ErrDenied
	}
	var known bool
	if err = q.tx.QueryRow("SELECT EXISTS(SELECT 1 FROM admissions WHERE workspace=? AND project=? AND issue_id=?)", q.w, q.p, s.reference(g).StorageID()).Scan(&known); err != nil {
		return s, 0, err
	}
	if known {
		return s, 0, domain.ErrConflict
	}
	return s, observed + previewLifetime, nil
}

func importObservation(preview bool) handler {
	return func(q *request) (any, error) {
		var v importInput
		if q.decode(&v) != nil || v.Version < 1 || !slug.MatchString(v.Probe) || !slug.MatchString(v.Sync) || !domain.ID(v.ID) || !domain.Digest(v.Revision) || !v.Draft.valid() {
			return nil, domain.ErrInvalid
		}
		if preview && (v.Accepted || v.Preview != "") {
			return nil, domain.ErrInvalid
		}
		if !preview && (!v.Accepted || !domain.Digest(v.Preview)) {
			return nil, domain.ErrDenied
		}
		p, err := q.plan(0)
		if err != nil {
			return nil, err
		}
		if p.Version != v.Version || !issueProvider(p.Config.Tracker) {
			return nil, domain.ErrStale
		}
		g, _, err := q.readGrant(p, v.Probe)
		if err != nil {
			return nil, err
		}
		s, sourceExpiry, err := q.importSource(p, g, v)
		if err != nil {
			return nil, err
		}
		var membership, expires int64
		if err = q.tx.QueryRow("SELECT w.version,c.expires FROM workspaces w JOIN connections c ON c.workspace=w.id WHERE w.id=? AND c.project=? AND c.version=? AND c.actor=? AND c.pin=? AND c.probe=?", q.w, q.p, p.Version, g.Actor, g.pin(), v.Probe).Scan(&membership, &expires); err != nil {
			return nil, err
		}
		key, created := q.r.Header.Get("Idempotency-Key"), q.now
		if !preview {
			key, created, err = q.previewKey(g.Actor, v.Preview)
			if err != nil {
				return nil, err
			}
		}
		receipt := importedObservation{Source: sourceObservation{Revision: s.Revision, State: s.State, Updated: s.Updated}, Issue: s.reference(g)}
		receipt.Issue.DependenciesClear = s.DependenciesClear
		digest := domain.Key("console.import.preview.v1", q.w, q.p, p.Digest, g.Actor, g.pin(), membership, v.Probe, v.Sync, receipt, v.Draft, key, created)
		if preview {
			return object{"preview_digest": digest, "provider": g.Provider, "number": s.Number, "observed_revision": s.Revision, "state": s.State,
				"dependencies_clear": s.DependenciesClear, "draft_digest": domain.Key(v.Draft), "tracker_write": false, "execution_authorized": false,
				"expires": min(created+previewLifetime, expires, sourceExpiry)}, nil
		}
		if digest != v.Preview {
			return nil, domain.ErrStale
		}
		return q.admitImport(p, g, s, receipt, v.Draft, digest)
	}
}

func (q *request) admitImport(p Plan, g trackerGrant, s trackerSummary, receipt importedObservation, d Draft, approval string) (any, error) {
	q.t = rand.Text()
	if _, err := q.tx.Exec("INSERT INTO tickets VALUES(?,?,?,?,?,?,1,?)", q.w, q.p, q.t, g.Actor, p.Version, approval, q.now); err != nil {
		return nil, err
	}
	if err := q.revision(p, 1, d, approval, "pending"); err != nil {
		return nil, err
	}
	if _, err := q.tx.Exec("UPDATE admissions SET issue_id=?,issue_url=? WHERE workspace=? AND project=? AND ticket=? AND revision=1", receipt.Issue.StorageID(), receipt.Issue.URL, q.w, q.p, q.t); err != nil {
		return nil, err
	}
	if err := q.saveObservation(p, g, s, receipt, 1); err != nil {
		return nil, err
	}
	return object{"ticket": q.t, "revision": 1, "observed_revision": s.Revision, "tracker_write": false, "execution_authorized": false}, nil
}

// The issue ID remains unique on admission one. A successor archives the
// reviewed observation without creating a second delivery for that issue.
func (q *request) saveObservation(p Plan, g trackerGrant, s trackerSummary, receipt importedObservation, rev int64) error {
	status, event := "read_import", "tracker_issue_imported"
	if rev > 1 {
		status, event = "read_revision", "tracker_change_adopted"
		if _, err := q.tx.Exec("UPDATE admissions SET issue_url=? WHERE workspace=? AND project=? AND ticket=? AND revision=?", receipt.Issue.URL, q.w, q.p, q.t, rev); err != nil {
			return err
		}
		s.Change = nil
	}
	var t Ticket
	t.Scope.Workspace, t.Scope.Project, t.Scope.Ticket, t.Scope.Revision = q.w, q.p, q.t, rev
	t.Creator = g.Actor
	if err := q.tx.QueryRow("SELECT subject FROM revisions WHERE workspace=? AND project=? AND ticket=? AND revision=?", q.w, q.p, q.t, rev).Scan(&t.Digest); err != nil {
		return err
	}
	marker := receipt.marker(t, p, g.pin())
	if !receipt.valid(t, p, g.pin(), marker) {
		return domain.ErrCorrupt
	}
	raw, err := json.Marshal(receipt)
	if err != nil {
		return err
	}
	if _, err = q.tx.Exec(`INSERT INTO issue_deliveries(workspace,project,ticket,revision,pin,marker,status,receipt,updated)
 VALUES(?,?,?,?,?,?,?,?,?)`, q.w, q.p, q.t, rev, g.pin(), marker, status, raw, q.now); err != nil {
		return err
	}
	s.Ticket = q.t
	raw, err = json.Marshal(s)
	if err != nil {
		return err
	}
	res, err := q.tx.Exec("UPDATE tracker_items SET summary=?"+pollScope+" AND native=?", raw, q.w, q.p, p.Version, g.Actor, g.pin(), s.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return domain.ErrStale
	}
	return q.emit(rev, event, "intake", status, marker)
}
