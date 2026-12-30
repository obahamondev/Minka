package console

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/obahamondev/Minka"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/store"
	"github.com/obahamondev/Minka/internal/workflow"
)

// AdmissionScope names existing records. The operator inspecting a stopped
// installation cannot use these identifiers as a login or a decision.
type AdmissionScope struct {
	Workspace, Project, Ticket, Creator, Reviewer string
	Revision                                      int64
	RevisionDigest                                string
}

// AdmissionReview is private input to the offline compiler. Never serialize
// the draft, provider identity or policy in the public receipt.
type AdmissionReview struct {
	Scope                 AdmissionScope        `json:"-"`
	Ticket                Ticket                `json:"-"`
	Policy                Plan                  `json:"-"`
	Ledger                store.ClosedAdmission `json:"-"`
	Members, Read, Source string                `json:"-"`
	ReadExpires           int64                 `json:"-"`
}

// ReadClosedAdmission holds the same exclusive lock as a stopped backup.
// No HTTP handlers, provider clients, credentials, migrations or reconcilers.
func ReadClosedAdmission(ctx context.Context, state, bindings string, s AdmissionScope) (AdmissionReview, error) {
	var none AdmissionReview
	for _, id := range []string{s.Workspace, s.Project, s.Ticket, s.Creator, s.Reviewer} {
		if len(id) != 26 || !slug.MatchString(id) {
			return none, domain.ErrInvalid
		}
	}
	if s.Creator == s.Reviewer || s.Revision < 1 || !domain.Digest(s.RevisionDigest) || observedTicket(s.Ticket) {
		return none, domain.ErrDenied
	}
	root, err := snapshotRoot(state)
	if err != nil {
		return none, domain.ErrDenied
	}
	lock, err := lockRoot(root, true)
	if err != nil {
		return none, domain.ErrBusy
	}
	defer lock.Close()
	file := filepath.Join(root, "console.sqlite")
	if checkControl(ctx, file, false) != nil {
		return none, domain.ErrCorrupt
	}
	db, err := sql.Open("sqlite3", frozenURI(file))
	if err != nil {
		return none, domain.ErrCorrupt
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return none, domain.ErrCorrupt
	}
	defer tx.Rollback()

	graph, err := workflow.Parse(minka.PreviewWorkflow())
	if err != nil || graph.Mode != "preview" {
		return none, domain.ErrCorrupt
	}
	b, err := OpenTrackerBindings(bindings)
	if err != nil || b == nil {
		return none, domain.ErrDenied
	}
	q := request{tx: tx, w: s.Workspace, p: s.Project, t: s.Ticket, c: &Server{graph: graph, bindings: b}, now: time.Now().Unix()}
	q.who.User.ID = s.Creator
	reviewer := q
	reviewer.who.User.ID = s.Reviewer
	var version int64
	if q.authorize("editor") != nil || reviewer.authorize("admin") != nil ||
		tx.QueryRow("SELECT version FROM workspaces WHERE id=?", s.Workspace).Scan(&version) != nil || version < 1 {
		return none, domain.ErrDenied
	}
	t, p, err := q.current(0)
	if err != nil || t.Creator != s.Creator || t.Scope.Revision != s.Revision || t.Digest != s.RevisionDigest || q.active(t, p) != nil ||
		t.Created < 1 || t.Updated < t.Created || t.Updated > q.now || t.Import == nil || t.Issue == nil {
		return none, domain.ErrStale
	}

	if t.State == "pending" && t.Run == "" {
		return none, domain.ErrUnknown
	}
	if t.State != "queued" || !domain.Digest(t.Run) {
		return none, domain.ErrStale
	}
	source, err := q.sourceRead(t, p)
	if err != nil {
		return none, err
	}
	dir := filepath.Join(root, "runs-"+q.p)
	if !private(dir, true) {
		return none, domain.ErrDenied
	}
	ledger, err := store.InspectAdmission(ctx, dir, t.Run, t.item(p), q.profile(p), p.Workflow, t.Digest, s.Revision, q.now)
	if err == domain.ErrUnknown {
		return none, err
	}
	if err != nil {
		return none, domain.ErrStale
	}
	// Bindings live outside the control-plane lock. Recheck registration
	// and file identity after inspecting the ledger, without opening a key.
	fresh, err := OpenTrackerBindings(bindings)
	if err != nil || fresh == nil {
		return none, domain.ErrDenied
	}
	q.c.bindings = fresh
	now := time.Now().Unix()
	g, ok := q.grantFor(p)
	if !ok || g.pin() != source.pin || !fresh.available(g.Read) || now < q.now || now >= min(source.expires, ledger.Deadline) || ctx.Err() != nil {
		return none, domain.ErrStale
	}
	meta, err := os.Lstat(filepath.Join(fresh.path, g.Read))
	if err != nil || !os.SameFile(meta, source.meta) || !meta.ModTime().Equal(source.meta.ModTime()) || meta.Size() != source.meta.Size() {
		return none, domain.ErrStale
	}
	members := domain.Key("console.members.v1", s.Workspace, s.Project, version, s.Creator, q.role, s.Reviewer, reviewer.role)
	return AdmissionReview{Scope: s, Ticket: t, Policy: p, Ledger: ledger, Members: members, Read: source.read, Source: source.identity, ReadExpires: source.expires}, nil
}

type readObservation struct {
	pin, read, identity string
	expires             int64
	meta                os.FileInfo
}

func (q *request) sourceRead(t Ticket, p Plan) (readObservation, error) {
	var none readObservation
	g, ok := q.grantFor(p)
	// Only GitHub's current probe attests the repository and branch head.
	// The other tracker probes alone cannot establish a Git checkout.
	if !ok || g.Issue != nil || g.Provider != "github" || g.Create != "" || g.Branch != p.Config.Branch || g.Base != p.Config.Base ||
		!t.Issue.Matches(g.binding(), g.target()) || !t.Issue.DependenciesClear || t.Import.State != "ready" {
		return none, domain.ErrDenied
	}
	c, err := q.connection(p)
	if err != nil || c.Status != "verified" || c.Receipt == nil || len(c.Probe) != 26 || !slug.MatchString(c.Probe) ||
		c.Updated < 1 || c.Updated > q.now || c.Expires != c.Updated+600 ||
		!slices.Equal(c.Receipt.Capabilities, []string{"metadata", "issues", "contents"}) {
		return none, domain.ErrStale
	}
	meta, err := os.Lstat(filepath.Join(q.c.bindings.path, g.Read))
	if err != nil || meta.ModTime().Unix() > c.Updated {
		return none, domain.ErrStale
	}
	poll, err := q.poll(p, g)
	if err != nil || poll.status != "synced" || poll.probe != c.Probe || len(poll.attempt) != 26 || !slug.MatchString(poll.attempt) ||
		poll.updated < c.Updated || poll.updated > q.now || poll.updated <= q.now-previewLifetime || poll.until != 0 {
		return none, domain.ErrStale
	}

	var raw []byte
	var modified int64
	var item trackerSummary
	err = q.tx.QueryRow("SELECT summary,modified FROM tracker_items"+pollScope+" AND native=?", q.w, q.p, p.Version, g.Actor, g.pin(), t.Issue.ID).Scan(&raw, &modified)
	if err != nil || domain.Strict(raw, &item) != nil || !item.valid(g) || item.Seen != poll.attempt || item.Change != nil ||
		item.Ticket != q.t || item.ID != t.Issue.ID || item.Number != t.Issue.Number || item.URL != t.Issue.URL || item.Revision != t.Import.Revision ||
		item.SourceState != "open" || item.State != "ready" || !item.DependenciesClear || modified < 1 || time.Unix(0, modified).Unix() != item.Updated ||
		item.Updated < t.Import.Updated || item.Updated > poll.updated {
		return none, domain.ErrStale
	}
	pending, err := q.needsSourceReview(t, p)
	if err != nil || pending {
		return none, domain.ErrStale
	}
	marker := (importedObservation{Source: *t.Import, Issue: *t.Issue}).marker(t, p, g.pin())
	link, err := json.Marshal(c.Receipt)
	if err != nil {
		return none, domain.ErrCorrupt
	}
	proof, err := q.readAnchors(t, p, g, marker, domain.Key(p.Digest, g.pin(), c.Probe, "verified", link), c.Updated,
		domain.Key(g.pin(), c.Probe, poll.attempt, "synced"), poll.updated)
	if err != nil {
		return none, err
	}
	return readObservation{
		pin: g.pin(), meta: meta, expires: min(c.Expires, poll.updated+previewLifetime),
		identity: domain.Key("console.provider.v1", g.pin(), t.Issue, t.Import, item.Revision, item.State, item.DependenciesClear),
		read:     domain.Key("console.read.v1", proof, g.pin(), meta.ModTime().UnixNano(), c.Probe, c.Receipt, c.Updated, c.Expires, poll.attempt, poll.updated, modified),
	}, nil
}

func (q *request) readAnchors(t Ticket, p Plan, g trackerGrant, marker, probe string, checked int64, sync string, synced int64) (string, error) {
	var verified, page, imported, admitted int64
	var approval string
	// Bind the exact probe, latest page, accepted read and engine handoff.
	// A manually submitted design cannot stand in for a worker SPEC.
	err := q.tx.QueryRow(`SELECT c.sequence,s.sequence,i.sequence,a.sequence,r.approval FROM revisions r
 JOIN tickets t ON t.workspace=r.workspace AND t.project=r.project AND t.id=r.ticket
 JOIN issue_deliveries d USING(workspace,project,ticket,revision)
 JOIN events i USING(workspace,project,ticket,revision)
 JOIN events a USING(workspace,project,ticket,revision)
 JOIN events c USING(workspace,project)
 JOIN events s USING(workspace,project)
 WHERE r.workspace=? AND r.project=? AND r.ticket=? AND r.revision=? AND r.author=?
 AND d.pin=? AND d.marker=? AND d.status IN ('read_import','read_revision')
 AND i.subject=d.marker AND i.occurred=d.updated AND i.state=d.status AND i.phase='intake'
 AND ((r.revision=1 AND i.kind='tracker_issue_imported' AND i.actor=r.author AND r.approval=t.preview)
 OR (r.revision>1 AND i.kind='tracker_change_adopted' AND i.actor!=r.author AND EXISTS(
   SELECT 1 FROM inbox x WHERE x.workspace=r.workspace AND x.project=r.project AND x.ticket=r.ticket
   AND x.revision=r.revision-1 AND x.subject=r.approval AND x.author=r.author AND x.responder=i.actor
   AND x.status='approved' AND x.expires>i.occurred)))
 AND (SELECT count(*) FROM events x WHERE x.workspace=r.workspace AND x.project=r.project AND x.ticket=r.ticket
      AND x.revision=r.revision AND x.kind='engine_admitted')=1
 AND a.kind='engine_admitted' AND a.state='queued' AND a.actor=r.author AND a.subject=? AND a.occurred=? AND a.sequence>i.sequence
 AND c.kind='tracker_checked' AND c.state='verified' AND c.actor=r.author AND c.ticket='' AND c.subject=? AND c.occurred=?
 AND s.kind='tracker_sync' AND s.state='synced' AND s.actor=r.author AND s.ticket='' AND s.subject=? AND s.occurred=? AND s.sequence>c.sequence
 AND NOT EXISTS(SELECT 1 FROM inbox x WHERE x.workspace=r.workspace AND x.project=r.project AND x.ticket=r.ticket AND x.revision=r.revision AND x.status='pending')
 AND NOT EXISTS(SELECT 1 FROM designs x WHERE x.workspace=r.workspace AND x.project=r.project AND x.ticket=r.ticket AND x.revision=r.revision)
 AND NOT EXISTS(SELECT 1 FROM policy_reviews x LEFT JOIN policy_decisions y USING(workspace,project,id)
 WHERE x.workspace=r.workspace AND x.project=r.project AND x.version=? AND x.expires>? AND y.id IS NULL)`,
		q.w, q.p, q.t, t.Scope.Revision, t.Creator, g.pin(), marker, t.Run, t.Updated, probe, checked, sync, synced, p.Version, q.now).Scan(&verified, &page, &imported, &admitted, &approval)
	if err != nil || !domain.Digest(approval) {
		return "", domain.ErrStale
	}
	return domain.Key("console.anchors.v1", q.w, q.p, q.t, verified, page, imported, admitted, probe, sync, marker, approval), nil
}
