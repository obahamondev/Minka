package store

import (
	"context"
	"database/sql"
	"errors"
	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/domain"
)

// Audit reports durable state only. It cannot dispatch an operation or
// infer provider success. It rechecks the version after reading the blobs.
type Audit struct {
	Run, State                                                                             string
	Version, Events, Attempts, Manifests, PendingEffects, UncertainNotices, UnsettledCosts int64
}

func (s *DB) Audit(ctx context.Context, id string, objects artifacts.Store) (Audit, error) {
	var a Audit
	r, e := s.Load(ctx, id)
	if e != nil {
		return a, e
	}
	if r.ID != id || objects == nil {
		return a, domain.ErrCorrupt
	}
	a.Run, a.State, a.Version = id, r.State, r.Version
	var last int64
	var final string
	rows, e := s.db.QueryContext(ctx, s.bind(`SELECT e.seq,e.version,e.state,o.op_key,o.state,o.receipt
 FROM state_events e LEFT JOIN outbox o ON o.seq=e.seq WHERE e.run_id=? ORDER BY e.seq`), id)
	if e != nil {
		return a, e
	}
	for rows.Next() {
		var seq, v int64
		var key, state, receipt string
		if e = rows.Scan(&seq, &v, &final, &key, &state, &receipt); e != nil || seq <= last || v != a.Events+1 || key != domain.Key(id, v) || state != "pending" && state != "unknown" && state != "sent" || state == "sent" && !domain.Digest(receipt) {
			rows.Close()
			return a, domain.ErrCorrupt
		}
		if state == "unknown" {
			a.UncertainNotices++
		}
		last = seq
		a.Events++
	}
	rows.Close()
	if e = rows.Err(); e != nil {
		return a, e
	}
	if a.Events != r.Version || final != r.State {
		return a, s.auditConflict(ctx, r)
	}
	type attempt struct {
		node, input, output, status string
		epoch                       int64
	}
	var history []attempt
	rows, e = s.db.QueryContext(ctx, s.bind("SELECT node,epoch,input_hash,manifest,state FROM attempts WHERE run_id=? ORDER BY epoch"), id)
	if e != nil {
		return a, e
	}
	for rows.Next() {
		var b attempt
		if e = rows.Scan(&b.node, &b.epoch, &b.input, &b.output, &b.status); e != nil {
			rows.Close()
			return a, e
		}
		history = append(history, b)
	}
	rows.Close()
	if e = rows.Err(); e != nil {
		return a, e
	}
	if int64(len(history)) != r.Epoch {
		return a, s.auditConflict(ctx, r)
	}
	active := 0
	for _, b := range history {
		a.Attempts++
		if b.epoch != a.Attempts || !domain.Digest(b.input) || !domain.ID(b.node) {
			return a, domain.ErrCorrupt
		}
		if b.status == "running" {
			active++
			if r.Active != b.node || r.Epoch != b.epoch {
				return a, s.auditConflict(ctx, r)
			}
		}
		if b.output == "" {
			continue
		}
		schema := b.node + ".v1"
		for _, n := range r.Workflow.Nodes {
			if n.ID == b.node && n.Emits != "" {
				schema = n.Emits
				break
			}
		}
		expect := artifacts.Manifest{Run: id, Node: b.node, Epoch: b.epoch, Input: b.input, Schema: schema}
		if _, e = artifacts.Read(ctx, objects, b.output, expect); e != nil {
			return a, domain.ErrCorrupt
		}
		a.Manifests++
	}
	if (r.Active == "" && active != 0) || (r.Active != "" && active != 1) {
		return a, s.auditConflict(ctx, r)
	}
	for node, rec := range r.Records {
		if rec.State != "succeeded" {
			continue
		}
		if node == "children" && rec.Epoch == 0 && r.Route == "split" {
			verified := map[string]string{}
			for _, childID := range r.Children {
				child, e := s.Load(ctx, childID)
				if e != nil || child.State != "fixture_verified" || child.Item.Project != r.Item.Project {
					return a, domain.ErrCorrupt
				}
				verified[childID] = child.Records["verify_staging"].Output
			}
			if len(verified) == 0 || rec.Output != domain.Key(verified) {
				return a, domain.ErrCorrupt
			}
			continue
		}
		if rec.Epoch == 0 {
			var grant string
			if e = s.db.QueryRowContext(ctx, s.bind("SELECT decision FROM grants WHERE run_id=? AND node=? AND subject=?"), id, node, rec.Output).Scan(&grant); e != nil || grant != "approved" {
				return a, domain.ErrCorrupt
			}
			continue
		}
		if rec.Epoch < 0 || rec.Epoch > int64(len(history)) {
			return a, domain.ErrCorrupt
		}
		b := history[rec.Epoch-1]
		if b.node != node || b.input != rec.Input || b.output != rec.Output || b.status != "succeeded" {
			return a, domain.ErrCorrupt
		}
	}
	var reserved, spent int64
	e = s.db.QueryRowContext(ctx, s.bind(`SELECT COUNT(CASE WHEN settled IS NULL THEN 1 END),
 COALESCE(SUM(CASE WHEN settled IS NULL THEN reserved ELSE 0 END),0),COALESCE(SUM(settled),0) FROM cost_holds WHERE run_id=?`), id).Scan(&a.UnsettledCosts, &reserved, &spent)
	if e != nil {
		return a, e
	}
	if reserved != r.Usage.ReservedMicros || spent != r.Usage.SpentMicros {
		return a, s.auditConflict(ctx, r)
	}
	if e = s.db.QueryRowContext(ctx, s.bind("SELECT COUNT(*) FROM operations WHERE run_id=? AND state IN ('started','unknown')"), id).Scan(&a.PendingEffects); e != nil {
		return a, e
	}
	if r.Active != "" {
		var slot int64
		e = s.db.QueryRowContext(ctx, s.bind("SELECT expires FROM slots WHERE run_id=? AND epoch=?"), id, r.Epoch).Scan(&slot)
		if errors.Is(e, sql.ErrNoRows) || slot != r.LeaseUntil {
			return a, s.auditConflict(ctx, r)
		}
		if e != nil {
			return a, e
		}
	}
	after, e := s.Load(ctx, id)
	if e != nil {
		return a, e
	}
	if after.Version != r.Version {
		return a, domain.ErrBusy
	}
	return a, nil
}
func (s *DB) auditConflict(ctx context.Context, r *Run) error {
	after, e := s.Load(ctx, r.ID)
	if e != nil {
		return e
	}
	if after.Version != r.Version {
		return domain.ErrBusy
	}
	return domain.ErrCorrupt
}
