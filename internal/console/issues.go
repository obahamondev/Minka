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

func (q *request) issueDraft(g trackerGrant, d Draft) tracker.IssueDraft {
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
	if !ok || !link.MayRequest || link.Receipt == nil || g.Create == "" || g.Provider != "github" {
		return g, receipt, domain.ErrWait
	}
	if !consent {
		return g, receipt, domain.ErrDenied
	}
	return g, *link.Receipt, nil
}

func (q *request) prepareIssue(p Plan, d Draft, approval string, g trackerGrant, pin tracker.Connection) error {
	issue := q.issueDraft(g, d)
	if !issue.Valid() {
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
		if t.Creator != q.who.User.ID || p.Config.Tracker != "github" {
			return nil, domain.ErrDenied
		}
		if v.Digest != t.Digest || t.Scope.Revision != 1 || q.active(t, p) != nil {
			return nil, domain.ErrStale
		}
		if !q.c.allow("issue-check:"+t.Creator, 12) {
			return nil, errLimit
		}
		g, pin, e := q.target(p, true)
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
		client, closeKeys, err := q.c.bindings.client(g, publish)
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
			if e != nil {
				return e
			}
			if fresh.Resource != g.Resource {
				return domain.ErrStale
			}
			receipt, err = client.InspectIssue(bounded, d)
		}
		if err != nil {
			if reserved {
				// If the reservation was not taken, leave the request prepared.
				// Once taken, every error is potentially a lost acknowledgement.
				_ = q.scoped(ctx, p, g, func() error { return q.deliveryState(g, d, "unknown", nil) })
			}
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
		if r == nil || !r.Valid(g.Scope) {
			return domain.ErrCorrupt
		}
		from, other = "reserved", "unknown"
		raw, _ = json.Marshal(r)
		id, url, next = r.ID, r.URL, "pending"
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

func (q *request) issue(t Ticket, p Plan) (*tracker.IssueReceipt, error) {
	if p.Config.Tracker == "local" {
		return nil, nil
	}
	var state, marker string
	var raw []byte
	var id, url sql.NullString
	err := q.tx.QueryRow(`SELECT d.status,d.marker,d.receipt,a.issue_id,a.issue_url FROM issue_deliveries d
 JOIN admissions a USING(workspace,project,ticket,revision)
 WHERE workspace=? AND project=? AND ticket=? AND revision=?`, q.w, q.p, q.t, t.Scope.Revision).Scan(&state, &marker, &raw, &id, &url)
	if errors.Is(err, sql.ErrNoRows) || !domain.Digest(marker) {
		return nil, domain.ErrCorrupt
	}
	if err != nil {
		return nil, err
	}
	if state != "verified" {
		if t.State != "issue_"+state || t.Run != "" || id.Valid || url.Valid || raw != nil {
			return nil, domain.ErrCorrupt
		}
		return nil, nil
	}
	var r tracker.IssueReceipt
	if domain.Strict(raw, &r) != nil || !r.Valid(p.Config.Scope) || r.ID != id.String || r.URL != url.String {
		return nil, domain.ErrCorrupt
	}
	return &r, nil
}
