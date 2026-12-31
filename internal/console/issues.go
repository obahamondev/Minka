package console

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/tracker"
)

func issueProvider(provider string) bool {
	return provider == "github" || provider == "jira" || provider == "linear"
}

func (q *request) issuePreview(g trackerGrant, draft Draft, publish bool) (object, error) {
	if !publish {
		return nil, nil
	}
	d := q.issueDraft(g, draft)
	if !d.ValidFor(g.Provider) {
		return nil, domain.ErrDenied
	}
	issue := object{"provider": g.Provider, "scope": g.Scope, "resource_id": g.Resource, "title": d.Title, "body": d.ContentFor(g.Provider)}
	if g.Provider == "github" {
		issue["repository"], issue["publisher_id"] = g.Scope, g.Publisher
	}
	for k, v := range map[string]string{"tenant": g.Tenant, "board_id": g.Board, "project_id": g.LinearProject, "issue_type_id": g.IssueType, "publisher_subject": g.Subject} {
		if v != "" {
			issue[k] = v
		}
	}
	return issue, nil
}

// Reopen the exact preview after reload. This handler does not renew consent,
// fetch credentials, touch the provider or extend the preview deadline.
func savedIssuePreview(q *request) (any, error) {
	p, e := q.plan(0)
	if e != nil {
		return nil, e
	}
	var data []byte
	var digest string
	var expires int64
	e = q.tx.QueryRow("SELECT digest,draft,expires FROM previews WHERE workspace=? AND project=? AND author=? AND version=?", q.w, q.p, q.who.User.ID, p.Version).Scan(&digest, &data, &expires)
	if e != nil {
		return nil, e
	}
	var draft Draft
	if domain.Strict(data, &draft) != nil || !draft.valid() {
		return nil, domain.ErrCorrupt
	}
	if expires <= q.now || digest != q.previewID(p, draft) {
		return nil, domain.ErrStale
	}
	publish := p.Config.Tracker != "local"
	g, _, e := q.target(p, publish)
	if e != nil {
		return nil, e
	}
	issue, e := q.issuePreview(g, draft, publish)
	if e != nil {
		return nil, e
	}
	return object{"digest": digest, "expires": expires, "draft": draft, "version": p.Version, "tracker": p.Config.Tracker, "issue": issue, "publish_issue": publish, "workflow_digest": p.Workflow, "policy_digest": p.Digest, "will_execute": false, "max_tokens": p.Config.MaxTokens, "max_cloud_usd": 0, "next": "confirm_ticket"}, nil
}

func (q *request) issueDraft(g trackerGrant, d Draft) tracker.IssueDraft {
	if g.Provider != "github" {
		return tracker.IssueDraft{Title: d.Title, Body: d.content(), Marker: domain.Key("project.issue.v1", q.w, q.p, g.Actor, g.Provider, g.Tenant, g.Resource, g.LinearProject, d)}
	}
	return tracker.IssueDraft{Title: d.Title, Body: d.content(), Marker: domain.Key("github.issue.v1", q.w, q.p, g.Actor, g.Resource, d)}
}

// An operator registration and a successful read are different requirements.
// Neither one replaces explicit consent for this exact external publication.
func (q *request) target(p Plan, consent bool) (trackerGrant, tracker.Connection, error) {
	var g trackerGrant
	var receipt tracker.Connection
	if p.Config.Tracker == "local" {
		if consent {
			return g, receipt, domain.ErrDenied
		}
		return g, receipt, nil
	}
	link, e := q.connection(p)
	if e != nil {
		return g, receipt, e
	}
	g, ok := q.grantFor(p)
	if link.Status == "rate_limited" {
		return g, receipt, errLimit
	}
	if !ok || !link.MayRequest || link.Receipt == nil || g.Create == "" || !issueProvider(g.Provider) {
		return g, receipt, domain.ErrWait
	}
	if !consent {
		return g, receipt, domain.ErrDenied
	}
	return g, *link.Receipt, nil
}

func (q *request) prepareIssue(p Plan, d Draft, approval string, g trackerGrant, pin tracker.Connection) error {
	issue := q.issueDraft(g, d)
	if !issue.ValidFor(g.Provider) {
		return domain.ErrDenied
	}
	if e := q.revision(p, 1, d, approval, "issue_requested"); e != nil {
		return e
	}
	res, e := q.tx.Exec(`INSERT INTO issue_deliveries(workspace,project,ticket,revision,pin,marker,status,updated)
 VALUES(?,?,?,1,?,?,'requested',?) ON CONFLICT(marker) DO NOTHING`, q.w, q.p, q.t, g.pin(), issue.Marker, q.now)
	if e != nil {
		return e
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return domain.ErrConflict
	}
	q.after = q.deliver(p, g, pin, issue, true)
	return nil
}

// publish is for a prepared intent that never crossed the durable send fence.
// sync only inspects the provider. Neither action can repeat a reserved write.
func issueAction(publish bool) handler {
	return func(q *request) (any, error) {
		var v struct {
			Digest  string `json:"revision_digest"`
			Publish bool   `json:"publish_issue"`
		}
		if q.decode(&v) != nil || !domain.Digest(v.Digest) || v.Publish != publish {
			return nil, domain.ErrInvalid
		}
		t, p, e := q.current(0)
		if e != nil {
			return nil, e
		}
		if t.Import != nil || t.Creator != q.who.User.ID || !issueProvider(p.Config.Tracker) {
			return nil, domain.ErrDenied
		}
		if v.Digest != t.Digest || t.Scope.Revision != 1 || q.active(t, p) != nil {
			return nil, domain.ErrStale
		}
		if !q.c.allow("issue-check:"+t.Creator, 12) {
			return nil, errLimit
		}
		var g trackerGrant
		var pin tracker.Connection
		if publish {
			g, pin, e = q.target(p, true)
		} else {
			link, err := q.connection(p)
			if err != nil {
				return nil, err
			}
			g, pin, e = q.readGrant(p, link.Probe)
		}
		if e != nil {
			return nil, e
		}
		d := q.issueDraft(g, t.Draft)
		var state string
		e = q.tx.QueryRow("SELECT status FROM issue_deliveries WHERE workspace=? AND project=? AND ticket=? AND revision=1 AND pin=? AND marker=?", q.w, q.p, q.t, g.pin(), d.Marker).Scan(&state)
		if e != nil {
			return nil, e
		}
		out := object{"ticket": q.t, "next": "inspect_ticket"}
		if state == "verified" {
			return out, nil
		}
		if publish && state != "requested" || !publish && state != "reserved" && state != "unknown" {
			return nil, domain.ErrConflict
		}
		q.after = q.deliver(p, g, pin, d, publish)
		return out, nil
	}
}

func (q *request) deliver(p Plan, g trackerGrant, pin tracker.Connection, d tracker.IssueDraft, publish bool) func(context.Context) error {
	return func(ctx context.Context) error {
		bounded, cancel := context.WithTimeout(ctx, 18*time.Second)
		defer cancel()
		client, closeKeys, err := q.trackerClient(bounded, p, g, publish, func() error {
			link, err := q.connection(p)
			if err != nil {
				return err
			}
			if link.Receipt == nil || domain.Key(*link.Receipt) != domain.Key(pin) || publish && !link.MayRequest {
				return domain.ErrStale
			}
			return nil
		})
		if err != nil {
			return err
		}
		defer closeKeys()
		var receipt tracker.IssueReceipt
		reserved := false
		if publish {
			// Freshly attest identity and branch before consuming a single-use
			// reservation. A race with a role or policy change fails closed.
			reserve := func() error {
				err := q.scoped(bounded, p, g, func() error {
					_, current, e := q.target(p, true)
					if e != nil {
						return e
					}
					if domain.Key(current) != domain.Key(pin) {
						return domain.ErrStale
					}
					return q.deliveryState(g, d, "reserved", nil)
				})
				reserved = err == nil
				return err
			}
			receipt, err = client.CreateIssue(bounded, d, pin, reserve)
		} else {
			fresh, e := client.Probe(bounded, pin.Branch)
			switch {
			case e != nil:
				err = e
			case !verified(p, g, fresh) || domain.Key(fresh) != domain.Key(pin):
				err = domain.ErrStale
			default:
				receipt, err = client.InspectIssue(bounded, d)
			}
		}
		if err != nil {
			// Once reserved, every error is potentially a lost acknowledgement.
			_ = q.scoped(ctx, p, g, func() error {
				if reserved {
					if e := q.deliveryState(g, d, "unknown", nil); e != nil {
						return e
					}
				}
				state, until := providerStatus(err, q.now)
				if state == "rate_limited" || state == "scope_changed" || state == "check_access" {
					_, e := q.tx.Exec("UPDATE connections SET status=?,receipt=NULL,updated=?,expires=?"+pollScope, state, q.now, until, q.w, q.p, p.Version, g.Actor, g.pin())
					return e
				}
				return nil
			})
			return err
		}
		return q.scoped(ctx, p, g, func() error { return q.deliveryState(g, d, "verified", &receipt) })
	}
}

func (q *request) deliveryState(g trackerGrant, d tracker.IssueDraft, to string, r *tracker.IssueReceipt) error {
	var raw []byte
	var id, url any
	next := "issue_" + to
	from, other := "requested", "requested"
	switch to {
	case "reserved":
	case "unknown":
		from, other = "reserved", "reserved"
	case "verified":
		if r == nil || !r.Matches(g.binding(), g.target()) {
			return domain.ErrCorrupt
		}
		from, other = "reserved", "unknown"
		raw, _ = json.Marshal(r)
		id, url, next = r.StorageID(), r.URL, "pending"
	default:
		return domain.ErrInvalid
	}
	res, e := q.tx.Exec(`UPDATE issue_deliveries SET status=?,receipt=?,updated=?
 WHERE workspace=? AND project=? AND ticket=? AND revision=1 AND pin=? AND marker=? AND status IN (?,?)`,
		to, raw, q.now, q.w, q.p, q.t, g.pin(), d.Marker, from, other)
	if e != nil {
		return e
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return domain.ErrStale
	}
	res, e = q.tx.Exec(`UPDATE admissions SET status=?,issue_id=?,issue_url=?,updated=?
 WHERE workspace=? AND project=? AND ticket=? AND revision=1 AND run_id IS NULL AND status IN (?,?)`,
		next, id, url, q.now, q.w, q.p, q.t, "issue_"+from, "issue_"+other)
	if e != nil {
		return e
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return domain.ErrStale
	}
	return q.emit(1, "issue_delivery", "intake", to, domain.Key(g.pin(), d.Marker, to, raw))
}

func (q *request) issue(t *Ticket, p Plan) (*tracker.IssueReceipt, error) {
	if p.Config.Tracker == "local" {
		return nil, nil
	}
	var state, marker, grant string
	var raw []byte
	var id, url sql.NullString
	err := q.tx.QueryRow(`SELECT d.status,d.marker,d.receipt,COALESCE(a.issue_id,(SELECT origin.issue_id FROM admissions origin WHERE origin.workspace=a.workspace AND origin.project=a.project AND origin.ticket=a.ticket AND origin.revision=1)),a.issue_url,d.pin FROM issue_deliveries d
 JOIN admissions a USING(workspace,project,ticket,revision)
 WHERE workspace=? AND project=? AND ticket=? AND revision=?`, q.w, q.p, q.t, t.Scope.Revision).Scan(&state, &marker, &raw, &id, &url, &grant)
	if errors.Is(err, sql.ErrNoRows) || !domain.Digest(marker) {
		return nil, domain.ErrCorrupt
	}
	if err != nil {
		return nil, err
	}
	if state == "read_import" || state == "read_revision" {
		if (state == "read_import") != (t.Scope.Revision == 1) {
			return nil, domain.ErrCorrupt
		}
		var record importedObservation
		if domain.Strict(raw, &record) != nil || !record.valid(*t, p, grant, marker) || record.Issue.StorageID() != id.String || record.Issue.URL != url.String {
			return nil, domain.ErrCorrupt
		}
		// Read-only correlation across the inspector and the private access report.
		// The validated marker covers both the source snapshot and the complete
		// local revision. Its correlation key cannot authorize a tracker request.
		t.Import = &record.Source
		t.ImportReference = domain.Key("console.import.reference.v1", marker)
		return &record.Issue, nil
	}
	if state != "verified" {
		if t.State != "issue_"+state || t.Run != "" || id.Valid || url.Valid || raw != nil {
			return nil, domain.ErrCorrupt
		}
		return nil, nil
	}
	var r tracker.IssueReceipt
	if domain.Strict(raw, &r) != nil || !r.ValidFor(p.Config.Tracker, p.Config.Scope) || r.StorageID() != id.String || r.URL != url.String {
		return nil, domain.ErrCorrupt
	}
	return &r, nil
}
