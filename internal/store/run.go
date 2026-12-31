package store

import (
	"context"
	"database/sql"
	"errors"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/workflow"
	"slices"
)

type Profile struct {
	Project, Version, Policy, Base, Target, Build, Scenario string
}

func (p Profile) Valid() bool {
	return domain.ID(p.Project) && domain.ID(p.Version) && domain.Digest(p.Policy) && domain.SHA(p.Base) && domain.ID(p.Target) && domain.ID(p.Build) && domain.ID(p.Scenario)
}

type Record struct {
	Approval             *Wait `json:",omitempty"`
	Epoch                int64
	Tries                int
	Input, Output, State string
}
type Wait struct {
	Evidence            string `json:",omitempty"`
	InspectAt           int64  `json:",omitempty"`
	Watch               *Watch `json:",omitempty"`
	Node, Kind, Subject string
	Cursor, Expires     int64
}
type Run struct {
	ChangeRequest                     string `json:",omitempty"`
	Children                          map[string]string
	ID, State, Reason, Pin            string
	Created, Deadline, Version, Epoch int64
	Item                              domain.Item
	Profile                           Profile
	Workflow                          workflow.Workflow
	Records                           map[string]Record
	Usage                             domain.Usage
	Active                            string
	LeaseUntil, RetryAt               int64
	Wait                              *Wait
	Route                             string
	Findings                          string
}

func (r *Run) pinned() bool {
	if r.Records == nil || r.Item.Validate() != nil || r.ChangeRequest != "" && !domain.Digest(r.ChangeRequest) {
		return false
	}
	for _, n := range r.Workflow.Nodes {
		if rec := r.Records[n.ID]; rec.Approval != nil && (!r.validGate(n, rec.Approval) || rec.State != "succeeded" || rec.Output != rec.Approval.Subject) {
			return false
		}
		if rec := r.Records[n.ID]; rec.State == "succeeded" && (rec.Input != r.Input(n) || !domain.Digest(rec.Output)) {
			return false
		}
	}
	if r.Route == "rollback" {
		if r.Workflow.Mode != "production" || r.Records["verify_production"].State != "succeeded" {
			return false
		}
		for _, n := range r.Nodes() {
			if rec := r.Records[n.ID]; rec.State == "succeeded" && (rec.Input != r.Input(n) || !domain.Digest(rec.Output)) {
				return false
			}
		}
	}
	return r.Workflow.Validate() == nil && r.Profile.Valid() && r.Profile.Project == r.Item.Project && r.Pin == domain.Key(r.Workflow, r.Profile, r.Item) && r.ID == domain.Key(r.Item.Ref.Key(), r.Pin)
}
func (r *Run) Terminal() bool {
	return slices.Contains([]string{"done", "pilot_verified", "fixture_verified", "staging_verified", "prod_verified", "rolled_back", "incident", "rejected", "duplicate", "canceled", "superseded", "report_delivered", "failed", "revoked"}, r.State)
}
func (r *Run) Nodes() []workflow.Node {
	nodes := r.Workflow.Nodes
	if r.Workflow.Mode == "pilot" {
		return nodes
	}
	switch r.Route {
	case "investigate":
		return []workflow.Node{{ID: "investigate", Kind: "agent", Needs: []string{"triage"}, Emits: "investigation.v1", Context: "fresh", Provider: r.Workflow.Provider}}
	case "split":
		return []workflow.Node{{ID: "split_gate", Kind: "wait", Needs: []string{"triage"}}, {ID: "split", Kind: "broker", Needs: []string{"split_gate"}, Emits: "children.v1"}, {ID: "children", Kind: "wait", Needs: []string{"split"}}}
	case "rollback":
		return []workflow.Node{{ID: "rollback", Kind: "deploy", Needs: []string{"verify_production"}, Emits: "rollback.v1", Environment: "production"}, {ID: "verify_rollback", Kind: "check", Needs: []string{"rollback"}, Emits: "verify_rollback.v1"}}
	}
	if r.Workflow.Mode != "production" {
		return nodes[:15]
	}
	return nodes
}
func (r *Run) Next() (workflow.Node, error) {
	for _, n := range r.Nodes() {
		if !n.Active() || r.Records[n.ID].State == "succeeded" {
			continue
		}
		for _, dep := range n.Needs {
			if r.Records[dep].State != "succeeded" {
				return workflow.Node{}, domain.ErrInvalid
			}
		}
		return n, nil
	}
	return workflow.Node{}, domain.ErrInvalid
}
func (r *Run) Input(n workflow.Node) string {
	var upstream []string
	for _, id := range n.Needs {
		upstream = append(upstream, r.Records[id].Output)
	}
	if n.ID == "implement" {
		upstream = append(upstream, r.Findings)
	}
	return domain.Key(r.Pin, n.ID, upstream)
}
func (r *Run) Held(node string, epoch int64, now int64) bool {
	return r.Active == node && r.Epoch == epoch && r.State == "running" && r.LeaseUntil > now && r.Deadline > now
}

// Current resolves the head revision using the immutable binding and native ID.
func (s *DB) Current(ctx context.Context, ref domain.Ref) (*Run, error) {
	if !ref.Valid() {
		return nil, domain.ErrInvalid
	}
	return decode(s.db.QueryRowContext(ctx, s.bind("SELECT r.snapshot FROM work_items AS w JOIN runs AS r ON w.current_run=r.id WHERE w.item_id=?"), ref.Key()))
}

type Admission struct {
	ID, State        string
	Duplicate, Stale bool
}

func (t *transaction) inbox(source, delivery, payload, id string) (string, bool, error) {
	var old, prev string
	e := t.row("SELECT payload_hash,run_id FROM event_inbox WHERE source=? AND delivery=?", source, delivery).Scan(&old, &prev)
	if e == nil {
		if old != payload {
			return "", false, domain.ErrConflict
		}
		return prev, true, nil
	}
	if !errors.Is(e, sql.ErrNoRows) {
		return "", false, e
	}
	return id, false, t.exec("INSERT INTO event_inbox VALUES(?,?,?,?,?)", source, delivery, payload, t.now, id)
}
func (t *transaction) release(r *Run, state string) error {
	if r.Active == "" {
		return nil
	}
	if e := t.exec("DELETE FROM slots WHERE run_id=? AND epoch=?", r.ID, r.Epoch); e != nil {
		return e
	}
	if e := t.exec("UPDATE attempts SET state=? WHERE run_id=? AND epoch=? AND state='running'", state, r.ID, r.Epoch); e != nil {
		return e
	}
	rec := r.Records[r.Active]
	rec.State = state
	r.Records[r.Active] = rec
	r.Active = ""
	r.LeaseUntil = 0
	return nil
}
func (t *transaction) stop(r *Run, state, reason string) error {
	node := r.Active
	if node != "" {
		if n, e := r.Next(); e == nil && n.Kind == "agent" {
			// Cancellation can race the final provider notification. Preserve
			// the turn reservation and mark its usage as unmeasured.
			r.Usage.Settle(nil)
		}
	}
	if r.Wait != nil {
		node = r.Wait.Node
	}
	if e := t.release(r, state); e != nil {
		return e
	}
	r.State = state
	r.Reason = reason
	r.Wait = nil
	return t.save(r, node, reason)
}
func (t *transaction) dependencies(r *Run) (bool, error) {
	for _, ref := range r.Item.BlockedBy {
		var project, state string
		e := t.row("SELECT w.project,r.state FROM work_items w JOIN runs r ON w.current_run=r.id WHERE w.item_id=?", ref.Key()).Scan(&project, &state)
		if errors.Is(e, sql.ErrNoRows) {
			return false, nil
		}
		if e != nil {
			return false, e
		}
		if project != r.Item.Project {
			return false, domain.ErrDenied
		}
		if state != "done" && !(r.Workflow.Mode == "fixture" && state == "fixture_verified") && !(r.Workflow.Mode == "preview" && state == "staging_verified") {
			return false, nil
		}
	}
	return true, nil
}
func (s *DB) Admit(ctx context.Context, item domain.Item, delivery string, w workflow.Workflow, p Profile) (Admission, error) {
	var a Admission
	if e := item.Validate(); e != nil {
		return a, e
	}
	if !domain.ID(delivery) || !p.Valid() || p.Project != item.Project || w.Validate() != nil {
		return a, domain.ErrInvalid
	}
	hash := domain.Key(item)
	e := s.write(ctx, func(t *transaction) error {
		if p.Target == "inbox" {
			if e := t.pinBinding(item.Binding, p.Policy); e != nil {
				return e
			}
		}
		var previous, project, rev, oldHash string
		var updated int64
		err := t.row("SELECT current_run,project,revision,updated_ns,payload_hash FROM work_items WHERE item_id=?", item.Ref.Key()).Scan(&previous, &project, &rev, &updated, &oldHash)
		exists := err == nil
		if !exists && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if exists && item.Project != project {
			return domain.ErrDenied
		}
		pin := domain.Key(w, p, item)
		id := domain.Key(item.Ref.Key(), pin)
		if exists {
			if item.Updated.UnixNano() < updated {
				a.Stale = true
				id = previous
			} else if oldHash == hash {
				id = previous
				a.Duplicate = true
			} else if item.Revision == rev && rev == item.ContentRevision() {
				// A comment can advance provider time without changing work.
				// Keep the activity watermark so an older edit cannot revive it.
				current, e := t.load(previous)
				if e != nil {
					return e
				}
				if current.Item.ContentRevision() != rev {
					return domain.ErrConflict
				}
				if e = t.exec("UPDATE work_items SET updated_ns=?,payload_hash=? WHERE item_id=? AND current_run=?", item.Updated.UnixNano(), hash, item.Ref.Key(), previous); e != nil {
					return e
				}
				id = previous
				a.Duplicate = true
			} else if item.Revision == rev || item.Updated.UnixNano() == updated {
				return domain.ErrConflict
			}
		}
		prior, dup, e := t.inbox("tracker:"+item.Binding, delivery, hash, id)
		if e != nil {
			return e
		}
		if dup || a.Stale || a.Duplicate {
			current, e := t.load(prior)
			if e != nil {
				return e
			}
			a.ID = prior
			a.State = current.State
			a.Duplicate = dup || a.Duplicate
			return nil
		}
		if len(item.BlockedBy) > 0 && item.Disposition() == "ready" {
			if e = t.validateLinks(item); e != nil {
				return e
			}
		}
		if exists {
			prev, e := t.load(previous)
			if e != nil {
				return e
			}
			if !prev.Terminal() {
				if e = t.stop(prev, "superseded", "revision_changed"); e != nil {
					return e
				}
			}
		}
		if e = t.exec(`INSERT INTO work_items VALUES(?,?,?,?,?,?,?,?)
 ON CONFLICT(item_id) DO UPDATE SET revision=excluded.revision,updated_ns=excluded.updated_ns,payload_hash=excluded.payload_hash,current_run=excluded.current_run`, item.Ref.Key(), item.Binding, item.Native, item.Project, item.Revision, item.Updated.UnixNano(), hash, id); e != nil {
			return e
		}
		r := &Run{ID: id, Pin: pin, Item: item, Workflow: w, Profile: p, Records: map[string]Record{}, Created: t.now, Deadline: t.now + int64(w.Defaults.Budget.Seconds), State: "queued"}
		switch d := item.Disposition(); d {
		case "ready":
			ok, e := t.dependencies(r)
			if e != nil {
				return e
			}
			if !ok {
				r.State = "waiting"
				r.Reason = "dependencies"
			}
		case "canceled":
			r.State = "canceled"
			r.Reason = "source_closed"
		default:
			r.State = "blocked"
			r.Reason = d
		}
		a.ID = id
		a.State = r.State
		return t.save(r, "intake", "received")
	})
	return a, e
}
func (s *DB) Cancel(ctx context.Context, id string) error {
	return s.write(ctx, func(t *transaction) error {
		r, e := t.load(id)
		if e != nil {
			return e
		}
		if r.Terminal() {
			return nil
		}
		return t.stop(r, "canceled", "canceled")
	})
}
func (s *DB) Revoke(ctx context.Context, policy string) error {
	if !domain.Digest(policy) {
		return domain.ErrInvalid
	}
	return s.write(ctx, func(t *transaction) error {
		if e := t.exec("INSERT INTO revocations VALUES(?,?) ON CONFLICT DO NOTHING", policy, t.now); e != nil {
			return e
		}
		rows, e := t.tx.QueryContext(ctx, "SELECT id FROM runs")
		if e != nil {
			return e
		}
		var ids []string
		for rows.Next() {
			var id string
			if e = rows.Scan(&id); e != nil {
				rows.Close()
				return e
			}
			ids = append(ids, id)
		}
		rows.Close()
		if e = rows.Err(); e != nil {
			return e
		}
		for _, id := range ids {
			r, e := t.load(id)
			if e != nil {
				return e
			}
			if r.Profile.Policy == policy && !r.Terminal() {
				if e = t.stop(r, "revoked", "policy_revoked"); e != nil {
					return e
				}
			}
		}
		return nil
	})
}
