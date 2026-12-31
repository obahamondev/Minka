package console

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/tracker"
)

type connectionView struct {
	IssueNumber int64 `json:"issue_number,omitempty"`
	ReadUntil   int64 `json:"read_until,omitempty"`

	Provider   string              `json:"provider"`
	Scope      string              `json:"scope,omitempty"`
	Status     string              `json:"status"`
	Probe      string              `json:"probe_id,omitempty"`
	Receipt    *tracker.Connection `json:"verified,omitempty"`
	Updated    int64               `json:"updated,omitempty"`
	Expires    int64               `json:"expires,omitempty"`
	MayRequest bool                `json:"create_configured"`
	Next       string              `json:"next"`
}

func verified(p Plan, g trackerGrant, r tracker.Connection) bool {
	return r.Resource == g.Resource && r.Provider == g.Provider && r.Scope == g.Scope && r.Tenant == g.Tenant && r.BoardID == g.Board && r.ProjectID == g.LinearProject && len(r.Capabilities) > 0 &&
		(r.Provider != "github" || r.Head == p.Config.Base && r.Branch == p.Config.Branch && r.Scope == p.Config.Repository)
}
func (q *request) connection(p Plan) (connectionView, error) {
	v := connectionView{Provider: p.Config.Tracker, Scope: p.Config.Scope, Status: "binding_required", Next: "ask_administrator"}
	if p.Config.Tracker == "local" {
		v.Status, v.Next = "local_only", "preview_ticket"
		return v, nil
	}
	g, ok := q.grantFor(p)
	if !ok {
		return v, nil
	}
	if l := g.Issue; l != nil {
		v.IssueNumber, v.ReadUntil = l.Number, l.Until
		if !g.active(q.now) {
			v.Status, v.Next = "reader_expired", "ask_administrator"
			return v, nil
		}
	}
	var raw []byte
	v.Next = "connect_tracker"
	e := q.tx.QueryRow(`SELECT status,probe,receipt,updated,expires FROM connections
 WHERE workspace=? AND project=? AND version=? AND actor=? AND pin=?`, q.w, q.p, p.Version, q.who.User.ID, g.pin()).Scan(&v.Status, &v.Probe, &raw, &v.Updated, &v.Expires)
	if errors.Is(e, sql.ErrNoRows) {
		v.Status = "connection_required"
		return v, nil
	}
	if e != nil {
		return v, e
	}
	if q.now >= v.Expires {
		v.Status = "expired"
		return v, nil
	}
	if v.Status == "checking" {
		v.Next = "check_connection"
	}
	if v.Status == "verified" {
		var receipt tracker.Connection
		if domain.Strict(raw, &receipt) != nil {
			return v, domain.ErrCorrupt
		}
		if !q.c.bindings.available(g.Read) {
			v.Status = "check_access"
			return v, nil
		}
		if !verified(p, g, receipt) {
			v.Status = "scope_changed"
			return v, nil
		}
		v.Receipt = &receipt
		v.Next = "read_only"
		if g.Create != "" && q.c.bindings.available(g.Create) {
			v.MayRequest = true
			v.Next = "preview_ticket"
		}
	}
	return v, nil
}
func connection(q *request) (any, error) {
	p, e := q.plan(0)
	if e != nil {
		return nil, e
	}
	return q.connection(p)
}

// Commit the attempt before the bounded provider call. A replay of the
// command returns the attempt ID and never repeats the network operation.
func probe(q *request) (any, error) {
	var input struct {
		Version int64 `json:"expected_version"`
	}
	if q.decode(&input) != nil || input.Version <= 0 {
		return nil, domain.ErrInvalid
	}
	p, e := q.plan(0)
	if e != nil {
		return nil, e
	}
	if p.Version != input.Version {
		return nil, domain.ErrStale
	}
	g, ok := q.grantFor(p)
	if !ok || !g.active(q.now) {
		return nil, domain.ErrWait
	}
	prior, e := q.connection(p)
	if e != nil {
		return nil, e
	}
	if prior.Status == "rate_limited" {
		return nil, errLimit
	}
	if prior.Status == "checking" {
		return nil, domain.ErrConflict
	}
	if !q.c.allow("probe:"+q.who.User.ID, 8) {
		return nil, errLimit
	}
	id := rand.Text()
	_, e = q.tx.Exec(`INSERT INTO connections VALUES(?,?,?,?,?,?,'checking',NULL,?,?)
 ON CONFLICT(workspace,project,version,actor) DO UPDATE SET pin=excluded.pin,probe=excluded.probe,status='checking',
 receipt=NULL,updated=excluded.updated,expires=excluded.expires`, q.w, q.p, p.Version, g.Actor, g.pin(), id, q.now, g.expires(q.now+30))
	if e != nil {
		return nil, e
	}
	q.after = func(ctx context.Context) error {
		bounded, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		client, closeKeys, err := q.trackerClient(bounded, p, g, false, func() error {
			link, err := q.connection(p)
			if err != nil {
				return err
			}
			if link.Status != "checking" || link.Probe != id {
				return domain.ErrStale
			}
			return nil
		})
		var receipt tracker.Connection
		if err == nil {
			defer closeKeys()
			receipt, err = client.Probe(bounded, p.Config.Branch)
		}
		if err == nil && !verified(p, g, receipt) {
			err = domain.ErrStale
		}
		return q.scoped(ctx, p, g, func() error {
			state, until := providerStatus(err, q.now)
			if until == 0 {
				until = q.now + 600
			}
			var payload []byte
			if state == "verified" {
				payload, _ = json.Marshal(receipt)
			}
			res, e := q.tx.Exec(`UPDATE connections SET status=?,receipt=?,updated=?,expires=?
 WHERE workspace=? AND project=? AND version=? AND actor=? AND pin=? AND probe=? AND status='checking' AND expires>?`,
				state, payload, q.now, g.expires(until), q.w, q.p, p.Version, g.Actor, g.pin(), id, q.now)
			if e != nil {
				return e
			}
			if n, _ := res.RowsAffected(); n != 1 {
				return domain.ErrStale
			}
			return q.emit(0, "tracker_checked", "intake", state, domain.Key(p.Digest, g.pin(), id, state, payload))
		})
	}
	return object{"probe_id": id, "next": "check_connection"}, nil
}

// Re-check session, membership, policy version and private binding at every
// transition across the provider boundary, including receipt collection.
func (q *request) scoped(ctx context.Context, p Plan, g trackerGrant, fn func() error) error {
	return q.c.s.write(ctx, func(tx *sql.Tx) error {
		q.tx = tx
		q.now = q.c.s.now().Unix()
		s, e := authenticate(tx, q.r, q.now)
		if e != nil {
			return e
		}
		if s.User.ID != g.Actor {
			return domain.ErrDenied
		}
		q.who = s
		if e = q.authorize("editor"); e != nil {
			return e
		}
		current, e := q.plan(0)
		if e != nil {
			return e
		}
		if current.Digest != p.Digest {
			return domain.ErrStale
		}
		if g.Read == sessionRef && !q.c.bindings.available(sessionRef) {
			return domain.ErrDenied
		}
		if active, ok := q.grantFor(current); !ok || !active.active(q.now) || active.pin() != g.pin() {
			return domain.ErrDenied
		}
		return fn()
	})
}
