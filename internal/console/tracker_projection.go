package console

import (
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/tracker"
)

type trackerSummary struct {
	Seen              string         `json:"observed_in,omitempty"`
	ID                string         `json:"id"`
	Number            string         `json:"number"`
	URL               string         `json:"url"`
	Revision          string         `json:"revision"`
	Updated           int64          `json:"updated"`
	Title             string         `json:"title,omitempty"`
	State             string         `json:"state"`
	SourceState       string         `json:"source_state,omitempty"`
	DependenciesClear bool           `json:"dependencies_clear"`
	Ticket            string         `json:"ticket,omitempty"`
	Change            *trackerChange `json:"change,omitempty"`
}
type trackerChange struct {
	ID       string `json:"id"`
	Base     string `json:"base_revision"`
	Observed string `json:"observed_revision"`
	Status   string `json:"status"`
	Sequence int64  `json:"sequence"`
}

var titlePrivate = regexp.MustCompile(`(?i)(@|[<>]|https?://|www\.|[0-9]{7,}|[a-z0-9_-]{24,}|password|secret|token|api[ _-]?key|bearer|lin_api_)`)

func visibleTitle(g trackerGrant, title string) bool {
	return g.ShowTitles && clean(title, 180, false) && !titlePrivate.MatchString(title)
}

func (s trackerSummary) reference(g trackerGrant) tracker.IssueReceipt {
	r := tracker.IssueReceipt{Provider: g.Provider, ID: s.ID, Number: s.Number, URL: s.URL, Tenant: g.Tenant, ProjectID: g.LinearProject}
	if g.Provider != "github" {
		r.Resource = g.Resource
	}
	return r
}
func (s trackerSummary) valid(g trackerGrant) bool {
	if g.Issue != nil && !g.Issue.Matches(s.ID, s.Number) {
		return false
	}
	return (s.Seen == "" || slug.MatchString(s.Seen) && len(s.Seen) == 26) && s.reference(g).Matches(g.binding(), g.target()) && domain.Digest(s.Revision) &&
		(s.Title == "" || visibleTitle(g, s.Title)) && (s.SourceState == "" || slug.MatchString(s.SourceState)) && (s.State == "ready" || s.State == "closed" || s.State == "open" || s.State == "unknown") &&
		(s.Ticket == "" || slug.MatchString(s.Ticket) && len(s.Ticket) == 26) &&
		(s.Change == nil || s.Ticket != "" && s.Change.Status == "review_required" && domain.Digest(s.Change.Base) && domain.Digest(s.Change.ID) && s.Change.Sequence > 0 && s.Change.Observed == s.Revision)
}

// Store a projection only, not the provider description, credential, raw
// response or a prompt. Older pages cannot regress a newer source revision.
func (q *request) ingestPage(p Plan, g trackerGrant, page tracker.Page, attempt string) error {
	for _, item := range page.Items {
		s := trackerSummary{Seen: attempt, ID: item.Native, Number: item.External, URL: item.URL, Updated: item.Updated.Unix(), Revision: item.ContentRevision(), State: item.State,
			DependenciesClear: item.DependenciesKnown && len(item.BlockedBy) == 0}
		if slug.MatchString(item.SourceState) && !domain.Sensitive([]byte(item.SourceState)) {
			s.SourceState = item.SourceState
		}
		if visibleTitle(g, item.Title) {
			s.Title = item.Title
		}
		if s.State == "unknown" && item.SourceState == "open" {
			s.State = "open"
		}
		if item.Binding != g.Alias || item.Project != q.p || !s.valid(g) {
			return tracker.Malformed
		}

		var old trackerSummary
		var raw []byte
		var stamp int64
		e := q.tx.QueryRow("SELECT modified,summary FROM tracker_items"+pollScope+" AND native=?", q.w, q.p, p.Version, g.Actor, g.pin(), s.ID).Scan(&stamp, &raw)
		if e == nil {
			if domain.Strict(raw, &old) != nil || !old.valid(g) || old.ID != item.Native {
				return domain.ErrCorrupt
			}
			if stamp > item.Updated.UnixNano() {
				continue
			}
			if stamp == item.Updated.UnixNano() && old.Revision != s.Revision {
				return domain.ErrConflict
			}
		} else if !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		if e = q.linkObservation(p, g, item, old, &s); e != nil {
			return e
		}
		raw, e = json.Marshal(s)
		if e != nil {
			return e
		}
		_, e = q.tx.Exec(`INSERT INTO tracker_items VALUES(?,?,?,?,?,?,?,?)
 ON CONFLICT(workspace,project,version,actor,pin,native) DO UPDATE SET modified=excluded.modified,summary=excluded.summary
 WHERE tracker_items.modified<excluded.modified OR tracker_items.summary!=excluded.summary`, q.w, q.p, p.Version, g.Actor, g.pin(), s.ID, item.Updated.UnixNano(), raw)
		if e != nil {
			return e
		}
	}
	return nil
}

func (q *request) linkObservation(p Plan, g trackerGrant, item domain.Item, old trackerSummary, s *trackerSummary) error {
	e := q.tx.QueryRow(`SELECT a.ticket FROM admissions a JOIN issue_deliveries d USING(workspace,project,ticket,revision)
 JOIN tickets t ON t.workspace=a.workspace AND t.project=a.project AND t.id=a.ticket
 WHERE a.workspace=? AND a.project=? AND t.version=? AND t.creator=? AND d.pin=? AND d.status IN ('verified','read_import') AND a.issue_id=?`,
		q.w, q.p, p.Version, g.Actor, g.pin(), s.reference(g).StorageID()).Scan(&s.Ticket)
	if errors.Is(e, sql.ErrNoRows) {
		return nil
	}
	if e != nil {
		return e
	}
	child := *q
	child.t = s.Ticket
	t, _, e := child.current(0)
	if e != nil {
		return e
	}
	if t.Issue == nil || t.Issue.ID != s.ID {
		return domain.ErrCorrupt
	}
	if old.Ticket == s.Ticket && old.Revision == s.Revision && (old.Change == nil || old.Change.Base == t.Digest) {
		s.Change = old.Change
		return nil
	}
	d := q.issueDraft(g, t.Draft)
	// A receipt only binds the approved text and initial delivery. A first
	// observation may already include an intervening edit.
	changed := item.Title != d.Title || item.Body != d.ContentFor(g.Provider) || s.URL != t.Issue.URL ||
		s.State == "closed" || s.DependenciesClear != t.Issue.DependenciesClear
	if t.Import != nil {
		changed = s.Revision != t.Import.Revision || s.URL != t.Issue.URL
	}
	if !changed && (old.Ticket == "" || old.Revision == s.Revision) {
		return nil
	}
	id := domain.Key("tracker.change.v1", q.w, q.p, g.pin(), t.Digest, s.Revision, item.Updated.UnixNano())
	v := trackerChange{ID: id, Base: t.Digest, Observed: s.Revision, Status: "review_required"}
	res, e := q.tx.Exec(`INSERT INTO tracker_changes(id,workspace,project,ticket,revision,sequence,base,observed,modified,pin,created)
 SELECT ?,?,?,?,?,COALESCE(MAX(sequence),0)+1,?,?,?,?,? FROM tracker_changes WHERE workspace=? AND project=? AND ticket=?
 ON CONFLICT(id) DO NOTHING`, id, q.w, q.p, s.Ticket, t.Scope.Revision, t.Digest, s.Revision, item.Updated.UnixNano(), g.pin(), q.now, q.w, q.p, s.Ticket)
	if e != nil {
		return e
	}
	if e = q.tx.QueryRow("SELECT sequence FROM tracker_changes WHERE id=? AND workspace=? AND project=? AND ticket=?", id, q.w, q.p, s.Ticket).Scan(&v.Sequence); e != nil {
		return e
	}
	s.Change = &v
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return err
	}
	rows, err := q.tx.Query(`UPDATE inbox SET status='superseded' WHERE workspace=? AND project=? AND ticket=? AND revision=? AND status='pending' AND kind IN ('change','design') RETURNING project,ticket,revision,subject`, q.w, q.p, s.Ticket, t.Scope.Revision)
	if err != nil {
		return err
	}
	if err = child.reportSuperseded(rows, "tracker_revision_changed"); err != nil {
		return err
	}
	return child.emit(t.Scope.Revision, "tracker_change_proposed", "intake", v.Status, id)
}
