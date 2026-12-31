package console

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"time"

	"github.com/obahamondev/Minka"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/telemetry"
	"github.com/obahamondev/Minka/internal/tracker"
	"github.com/obahamondev/Minka/internal/workflow"
)

// AccessScope describes one private operator inquiry. No login, credential,
// provider request, migration, or write is performed by the reader.
type AccessScope struct {
	Workspace, Project, Actor string
	Login, Ticket, Bindings   string
	SingleReader              bool
}

type LoginObservation struct {
	Provider    string `json:"provider"`
	Reference   string `json:"reference"`
	At          int64  `json:"login_utc_seconds"`
	Linked      bool   `json:"prior_link_confirmation"`
	Renewals    int    `json:"actor_renewals"`
	Logouts     int    `json:"actor_logouts"`
	Revocations int    `json:"operator_revocations"`
}
type IssueObservation struct {
	ImportReference  string        `json:"import_reference,omitempty"`
	PriorUncertainty bool          `json:"prior_lost_acknowledgement"`
	Provider         string        `json:"provider"`
	Action           string        `json:"action"`
	At               int64         `json:"intake_utc_seconds"`
	Receipt          string        `json:"receipt_reference"`
	Destination      string        `json:"destination_reference"`
	Probe            bool          `json:"verified_probe_in_window"`
	ReadBack         bool          `json:"later_scoped_read"`
	Changes          int           `json:"observed_changes"`
	SingleReader     *ReaderChecks `json:"single_issue,omitempty"`
}
type AccessEvidence struct {
	Schema       string            `json:"schema"`
	Commit       string            `json:"controller_sha"`
	Window       string            `json:"window_digest"`
	Scope        string            `json:"scope_reference"`
	Role         string            `json:"role_at_collection"`
	Login        *LoginObservation `json:"login,omitempty"`
	Tracker      *IssueObservation `json:"tracker,omitempty"`
	LiveVerified bool              `json:"live_verified"`
	Proof        string            `json:"proof,omitempty"`
}

var errAccessScope = errors.New("ineligible or incomplete observation for this project, actor and window")

// CollectAccess correlates local audit entries with a separately pinned and
// complete HTTP window. It cannot establish external authorship, session
// continuity or the provider's current state. Never award a live gate here.
func CollectAccess(ctx context.Context, state string, s AccessScope, window *telemetry.Window) (AccessEvidence, error) {
	var out AccessEvidence
	if window == nil || (s.SingleReader && (s.Login != "" || s.Ticket != "" || s.Bindings == "")) ||
		(!s.SingleReader && (s.Login == "" && s.Ticket == "" || (s.Ticket == "") != (s.Bindings == ""))) {
		return out, domain.ErrInvalid
	}
	for _, id := range []string{s.Workspace, s.Project, s.Actor} {
		if !slug.MatchString(id) || len(id) != 26 {
			return out, domain.ErrInvalid
		}
	}
	if s.Ticket != "" && (!slug.MatchString(s.Ticket) || len(s.Ticket) != 26) {
		return out, domain.ErrInvalid
	}
	switch s.Login {
	case "", "google", "github", "microsoft":
	default:
		return out, domain.ErrInvalid
	}
	report, e := window.Report(nil)
	if e != nil || report.Responses == 0 || report.Successful == 0 {
		return out, errAccessScope
	}
	start, e := time.Parse(time.RFC3339Nano, report.Start)
	if e != nil {
		return out, errAccessScope
	}
	end, e := time.Parse(time.RFC3339Nano, report.End)
	if e != nil {
		return out, errAccessScope
	}
	root, e := snapshotRoot(state)
	if e != nil {
		return out, errAccessScope
	}
	lock, e := lockRoot(root, true)
	if e != nil {
		return out, e
	}
	defer lock.Close()
	file := filepath.Join(root, "console.sqlite")
	if e := checkControl(ctx, file, false); e != nil {
		return out, errAccessScope
	}
	db, e := sql.Open("sqlite3", frozenURI(file))
	if e != nil {
		return out, errAccessScope
	}
	defer db.Close()
	tx, e := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if e != nil {
		return out, errAccessScope
	}
	defer tx.Rollback()
	q := &request{tx: tx, w: s.Workspace, p: s.Project, t: s.Ticket, now: end.Unix()}
	q.who.User.ID = s.Actor
	required := "viewer"
	if s.Ticket != "" {
		required = "editor"
	}
	if s.SingleReader {
		required = "owner"
	}
	if q.authorize(required) != nil {
		return out, errAccessScope
	}
	if s.SingleReader {
		if s.Ticket, e = q.singleReaderTicket(s.Bindings); e != nil {
			return out, e
		}
		q.t = s.Ticket
	}
	scope := domain.Key("access.scope.v1", report.Digest, q.w, q.p, s.Actor, s.Ticket)
	evidence := AccessEvidence{Schema: "minka.access.observations.v1", Commit: report.Commit, Window: report.Digest, Scope: scope, Role: q.role}
	if s.Login != "" {
		evidence.Login, e = q.loginObservation(s.Login, start.Unix(), scope, window)
		if e != nil {
			return out, errAccessScope
		}
	}
	if s.Ticket != "" {
		g, e := workflow.Parse(minka.PreviewWorkflow())
		if e != nil || g.Mode != "preview" || g.Validate() != nil {
			return out, errAccessScope
		}
		bindings, e := OpenTrackerBindings(s.Bindings)
		if e != nil || bindings == nil {
			return out, errAccessScope
		}
		q.c = &Server{graph: g, bindings: bindings}
		evidence.Tracker, e = q.issueObservation(start.Unix(), scope, window)
		if e != nil {
			return out, errAccessScope
		}
	}
	evidence.Proof = domain.Key(evidence.Schema, evidence)
	return evidence, nil
}

func loginAnchor(provider, actor, subject string, at int64) string {
	return domain.Key("access.callback.v1", provider, actor, subject, at)
}
func (q *request) trackerAnchor(kind, subject string, at int64) string {
	return domain.Key("access.tracker.v1", q.w, q.p, q.who.User.ID, kind, subject, at)
}

func (q *request) loginObservation(provider string, since int64, scope string, window *telemetry.Window) (*LoginObservation, error) {
	a := q.who.User.ID
	v := &LoginObservation{Provider: provider}
	var n, seq int64
	var subject string
	// The provider callback and creation of a session are adjacent entries
	// of one transaction. A later password login is not a provider callback.
	e := q.tx.QueryRow(`SELECT count(*),coalesce(min(i.sequence),0),coalesce(min(i.subject),''),coalesce(min(i.occurred),0)
FROM audit i JOIN audit s ON s.sequence=i.sequence+1 AND s.actor=i.actor AND s.action='login' AND s.scope='session' AND s.occurred=i.occurred
WHERE i.actor=? AND i.scope='identity' AND i.action=? AND i.occurred BETWEEN ? AND ?`, a, "login_"+provider, since, q.now).Scan(&n, &seq, &subject, &v.At)
	if e != nil || n != 1 || !domain.Digest(subject) {
		return nil, errAccessScope
	}
	if !window.Observed(loginAnchor(provider, a, subject, v.At)) {
		return nil, errAccessScope
	}
	v.Reference = domain.Key("access.login.v1", scope, seq, subject, v.At)
	if e = q.tx.QueryRow("SELECT EXISTS(SELECT 1 FROM audit WHERE actor=? AND action='identity_linked' AND scope='identity' AND subject=? AND sequence<?)", a, subject, seq).Scan(&v.Linked); e != nil {
		return nil, e
	}
	// These are actor counts, not proof that two events used the same cookie.
	e = q.tx.QueryRow(`SELECT count(*) FILTER(WHERE action='renew' AND scope='session'),
 count(*) FILTER(WHERE action='logout' AND scope='session'),count(*) FILTER(WHERE action='operator_revoke' AND scope='operator')
 FROM audit WHERE actor=? AND sequence>? AND occurred BETWEEN ? AND ?`, a, seq+1, v.At, q.now).Scan(&v.Renewals, &v.Logouts, &v.Revocations)
	return v, e
}

func (q *request) issueObservation(since int64, scope string, window *telemetry.Window) (*IssueObservation, error) {
	t, p, e := q.current(1)
	if e != nil || t.Creator != q.who.User.ID || t.Issue == nil || t.Created > q.now {
		return nil, errAccessScope
	}
	active, e := q.plan(0)
	g, ok := q.grantFor(p)
	if e != nil || !ok || active.Digest != p.Digest || !t.Issue.Matches(g.binding(), g.target()) {
		return nil, errAccessScope
	}
	v := &IssueObservation{Provider: g.Provider, Destination: domain.Key("access.destination.v1", scope, g.pin(), p.Digest)}
	var marker string
	var raw []byte
	e = q.tx.QueryRow(`SELECT marker,status,receipt,updated FROM issue_deliveries WHERE workspace=? AND project=? AND ticket=? AND revision=1 AND pin=?`,
		q.w, q.p, q.t, g.pin()).Scan(&marker, &v.Action, &raw, &v.At)
	if e != nil || v.At < t.Created || v.At < since || v.At > q.now {
		return nil, errAccessScope
	}
	event, subject := "tracker_issue_imported", marker
	switch v.Action {
	case "read_import":
		if t.Import == nil || t.ImportReference != domain.Key("console.import.reference.v1", marker) {
			return nil, errAccessScope
		}
		v.ImportReference = t.ImportReference
	case "verified":
		if t.Import != nil || marker != q.issueDraft(g, t.Draft).Marker {
			return nil, errAccessScope
		}
		event, subject = "issue_delivery", domain.Key(g.pin(), marker, v.Action, raw)
	default:
		return nil, errAccessScope
	}
	var seq int64
	if e = q.tx.QueryRow(`SELECT sequence FROM events WHERE workspace=? AND project=? AND actor=? AND ticket=? AND revision=1 AND kind=? AND state=? AND occurred=? AND subject=?`,
		q.w, q.p, g.Actor, q.t, event, v.Action, v.At, subject).Scan(&seq); e != nil {
		return nil, e
	}
	if !window.Observed(q.trackerAnchor(event, subject, v.At)) {
		return nil, errAccessScope
	}
	if v.Action == "verified" {
		e = q.tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM events WHERE workspace=? AND project=? AND actor=? AND ticket=? AND revision=1 AND kind='issue_delivery' AND state='unknown' AND sequence<? AND subject=?)`,
			q.w, q.p, g.Actor, q.t, seq, domain.Key(g.pin(), marker, "unknown", []byte(nil))).Scan(&v.PriorUncertainty)
		if e != nil {
			return nil, e
		}
	}
	v.Receipt = domain.Key("access.issue.v1", scope, seq, subject, t.Digest, t.Issue)
	e = q.tx.QueryRow(`SELECT count(*) FROM tracker_changes c JOIN events e ON e.workspace=c.workspace AND e.project=c.project AND e.ticket=c.ticket AND e.subject=c.id
 WHERE c.workspace=? AND c.project=? AND c.ticket=? AND c.pin=? AND c.created BETWEEN ? AND ? AND e.actor=? AND e.kind='tracker_change_proposed' AND e.sequence>?`, q.w, q.p, q.t, g.pin(), v.At, q.now, g.Actor, seq).Scan(&v.Changes)
	if e != nil {
		return nil, e
	}
	if g.Read == sessionRef && g.Issue != nil && v.Action == "read_import" {
		if v.SingleReader, e = q.readerChecks(p, g, marker, t.Issue.ID, seq, since, window); e != nil {
			return nil, e
		}
		// Generic fields below describe the last *current* connection.
		// A historical check must never restore an invalidated receipt.
	}
	var probe string
	var checked int64
	e = q.tx.QueryRow("SELECT receipt,probe,updated FROM connections"+pollScope+" AND status='verified' AND updated BETWEEN ? AND ?",
		q.w, q.p, p.Version, g.Actor, g.pin(), since, q.now).Scan(&raw, &probe, &checked)
	if errors.Is(e, sql.ErrNoRows) {
		return v, nil
	}
	var link tracker.Connection
	if e != nil || domain.Strict(raw, &link) != nil || !verified(p, g, link) {
		return nil, errAccessScope
	}
	e = q.tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM events WHERE workspace=? AND project=? AND actor=? AND kind='tracker_checked' AND state='verified' AND occurred=? AND subject=?)`,
		q.w, q.p, g.Actor, checked, domain.Key(p.Digest, g.pin(), probe, "verified", raw)).Scan(&v.Probe)
	if e != nil || !v.Probe {
		return nil, errAccessScope
	}
	v.Probe = window.Observed(q.trackerAnchor("tracker_checked", domain.Key(p.Digest, g.pin(), probe, "verified", raw), checked))
	poll, e := q.poll(p, g)
	if e != nil {
		return nil, e
	}
	if poll.status != "synced" || poll.probe != probe || poll.updated < v.At || poll.updated > q.now {
		return v, nil
	}
	e = q.tx.QueryRow("SELECT summary FROM tracker_items"+pollScope+" AND native=?", q.w, q.p, p.Version, g.Actor, g.pin(), t.Issue.ID).Scan(&raw)
	if errors.Is(e, sql.ErrNoRows) {
		return v, nil
	}
	var s trackerSummary
	if e != nil || domain.Strict(raw, &s) != nil || !s.valid(g) || s.Ticket != q.t || s.reference(g).StorageID() != t.Issue.StorageID() {
		return nil, errAccessScope
	}
	if s.Seen != poll.attempt {
		return v, nil
	}
	e = q.tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM events WHERE workspace=? AND project=? AND actor=? AND kind='tracker_sync' AND state='synced' AND occurred=? AND sequence>? AND subject=?)`,
		q.w, q.p, g.Actor, poll.updated, seq, domain.Key(g.pin(), probe, poll.attempt, "synced")).Scan(&v.ReadBack)
	v.ReadBack = v.ReadBack && window.Observed(q.trackerAnchor("tracker_sync", domain.Key(g.pin(), probe, poll.attempt, "synced"), poll.updated))
	return v, e
}
