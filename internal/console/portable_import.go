package console

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/obahamondev/Minka"
	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/phase"
	"github.com/obahamondev/Minka/internal/portable"
	"github.com/obahamondev/Minka/internal/workflow"
)

// The local operator already controls this service's private database. Owner
// identifies the existing destination and attribution, not a web login.
type PilotTarget struct {
	Workspace, Project, Owner, Policy string
}

func (t PilotTarget) Pin() string {
	for _, id := range []string{t.Workspace, t.Project, t.Owner} {
		if len(id) != 26 || !slug.MatchString(id) {
			return ""
		}
	}
	if !domain.Digest(t.Policy) {
		return ""
	}
	return domain.Key("console.portable.destination.v1", t, portableTicket)
}

type PilotImport struct {
	PilotTarget
	State, Request, Manifest string
	PacketDigest             string
	Packet, Ticket           []byte
	Actions                  portable.Actions
}

func (in PilotTarget) authorize(c *Server, tx *sql.Tx) (*request, Plan, error) {
	q := &request{c: c, tx: tx, w: in.Workspace, p: in.Project, t: portableTicket, now: c.s.now().Unix()}
	q.who.User.ID = in.Owner
	var owner string
	if q.authorize("owner") != nil || tx.QueryRow("SELECT owner_id FROM workspaces WHERE id=?", q.w).Scan(&owner) != nil || owner != in.Owner {
		return nil, Plan{}, domain.ErrDenied
	}
	p, e := q.plan(0)
	if e != nil || p.Digest != in.Policy || p.Config.Tracker != "local" || !strings.EqualFold(p.Config.Repository, portable.Repository) {
		return nil, Plan{}, domain.ErrStale
	}
	return q, p, nil
}

// ImportPilot is a local CLI operation. There is no HTTP importer or generic
// receipt ingestion. Check scope both before public reads and at commit.
func (s *Store) ImportPilot(ctx context.Context, in PilotImport) (map[string]any, error) {
	target := in.Pin()
	if target == "" || !domain.Digest(in.Request) || !domain.Digest(in.Manifest) || domain.Hash(in.Ticket) != portable.TicketHash {
		return nil, domain.ErrInvalid
	}
	graph, e := workflow.Parse(minka.PreviewWorkflow())
	if e != nil || graph.Mode != "preview" {
		return nil, domain.ErrDenied
	}
	c := &Server{s: s, graph: graph}
	var dest Plan
	if e = s.write(ctx, func(tx *sql.Tx) error { _, p, e := in.PilotTarget.authorize(c, tx); dest = p; return e }); e != nil {
		return nil, e
	}
	packet, digest := in.Packet, in.PacketDigest
	ci := in.Actions != (portable.Actions{})
	switch {
	case in.State != "" && len(packet) == 0 && digest == "" && private(in.State, true):
		x := portable.Run{State: in.State, Ticket: in.Ticket}
		packet, e = x.Export(in.Request, in.Manifest, target)
		if e != nil {
			return nil, e
		}
		digest = domain.Hash(packet)
	case in.State == "" && len(packet) > 0 && domain.Digest(digest) && ci:
		// Transported evidence must also pass a fresh independent CI read.
	default:
		return nil, domain.ErrInvalid
	}
	a, b, e := portable.Receive(in.Ticket, packet, digest, in.Request, in.Manifest, target)
	if e != nil {
		return nil, e
	}
	if a.Base != dest.Config.Base || a.Model != dest.Config.Model {
		return nil, domain.ErrStale
	}
	if ci {
		a, e = a.CheckActions(ctx, in.Ticket, in.Actions)
		if e != nil {
			return nil, e
		}
	}
	var item domain.Item
	var d phase.Design
	if domain.Strict(in.Ticket, &item) != nil || b.Decode("architecture.json", &d) != nil {
		return nil, domain.ErrCorrupt
	}
	draft := Draft{Title: item.Title, Context: "Synthetic portable pilot", Requirements: []string{item.Body}}
	for _, ac := range d.Criteria {
		draft.Criteria = append(draft.Criteria, ac.ID+" · "+ac.Input+" · "+ac.Expected)
	}
	var changed bool
	e = s.write(ctx, func(tx *sql.Tx) error {
		q, p, e := in.PilotTarget.authorize(c, tx)
		if e != nil {
			return e
		}
		changed, e = q.storePilot(p, a, digest, draft, b)
		return e
	})
	if e != nil {
		return nil, e
	}
	return observationReceipt(in.PilotTarget, pilotView(a), changed), nil
}

func observationReceipt(in PilotTarget, a observedRun, changed bool) object {
	return object{"ticket": a.Ticket, "revision": 1, "status": a.status, "changed": changed, "execution": "portable_observation", "worker_authorized": false,
		"usage": portableUsage(a), "evidence": portableLinks(a), "inspector": fmt.Sprintf("%s/workspaces/%s/projects/%s/tickets/%s", api, in.Workspace, in.Project, a.Ticket)}
}

// The only allowed update is a matching journal gaining its first verified
// Actions pair. Replaying it does not advance the project cursor.
func (q *request) storePilot(p Plan, a portable.Archive, packet string, d Draft, b artifacts.Bundle) (bool, error) {
	if !d.valid() || q.t != portableTicket || !domain.Digest(packet) {
		return false, domain.ErrDenied
	}
	if _, e := a.Review(b); e != nil {
		return false, e
	}
	data, e := json.Marshal(a)
	if e != nil || len(data) > portable.MaxTransferBytes || domain.Sensitive(data) {
		return false, domain.ErrCorrupt
	}
	digest, status := q.portablePin(packet, data), a.StatusCode()
	var saved string
	e = q.tx.QueryRow("SELECT packet FROM portable_imports WHERE workspace=? AND project=? AND ticket=? AND revision=1", q.w, q.p, q.t).Scan(&saved)
	switch {
	case e == nil:
		t, oldPlan, e := q.current(1)
		if e != nil || oldPlan.Digest != p.Digest || t.Creator != q.who.User.ID || saved != packet || domain.Key(t.Draft) != domain.Key(d) {
			return false, domain.ErrConflict
		}
		old, e := q.archive()
		if e != nil {
			return false, e
		}
		if _, _, e = q.portableDesign(t, a.Manifest); e != nil {
			return false, e
		}
		if domain.Key(old) == domain.Key(a) {
			return false, nil
		}
		if old.CI != nil || a.CI == nil || domain.Key(old.Journal) != domain.Key(a.Journal) {
			return false, domain.ErrConflict
		}
		if _, e = q.tx.Exec(`UPDATE portable_imports SET status=?,observed=?,digest=? WHERE workspace=? AND project=? AND ticket=? AND revision=1`,
			status, data, digest, q.w, q.p, q.t); e != nil {
			return false, e
		}
		if _, e = q.tx.Exec(`UPDATE admissions SET status=?,updated=? WHERE workspace=? AND project=? AND ticket=? AND revision=1`, status, q.now, q.w, q.p, q.t); e != nil {
			return false, e
		}
	case errors.Is(e, sql.ErrNoRows):
		raw, e := json.Marshal(b)
		if e != nil || len(raw) > 1536<<10 {
			return false, domain.ErrBudget
		}
		if _, e = q.tx.Exec("INSERT INTO tickets VALUES(?,?,?,?,?,?,1,?)", q.w, q.p, q.t, q.who.User.ID, p.Version, a.Request, q.now); e != nil {
			return false, domain.ErrConflict
		}
		if e = q.revision(p, 1, d, a.Decision, status); e != nil {
			return false, e
		}
		if _, e = q.tx.Exec("INSERT INTO designs VALUES(?,?,?,1,?,?,?,?)", q.w, q.p, q.t, a.Manifest, raw, q.who.User.ID, q.now); e != nil {
			return false, e
		}
		if _, e = q.tx.Exec("INSERT INTO portable_imports VALUES(?,?,?,1,?,?,?,?,?)", q.w, q.p, q.t, a.Request, packet, status, data, digest); e != nil {
			return false, domain.ErrConflict
		}
		if e = q.emit(1, "portable_spec_observed", "spec", "succeeded", a.Manifest); e != nil {
			return false, e
		}
		if e = q.emit(1, "portable_spec_approved", "spec", "approved", a.Decision); e != nil {
			return false, e
		}
		if e = q.emit(1, "portable_candidate_observed", "implement", "waiting_for_independent_ci", a.Candidate); e != nil {
			return false, e
		}
	default:
		return false, e
	}
	if a.CI != nil {
		if e = q.emit(1, "portable_build_verified", "build", "verified", a.CI.Proof); e != nil {
			return false, e
		}
		if e = q.emit(1, "portable_qa_verified", "qa_review", status, a.CI.Proof); e != nil {
			return false, e
		}
	}
	return true, audit(q.tx, q.who.User.ID, "operator_portable_import", domain.Key(q.w, q.p, q.t, 1), digest, q.now)
}
