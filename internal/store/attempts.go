package store

import (
	"context"

	"github.com/obahamondev/Minka/internal/agent"
	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/domain"
)

// Attempt is a historical record. Failed and superseded outputs remain
// queryable but never re-enter the set of successful workflow inputs.
type Attempt struct {
	Epoch, Started               int64
	Node, State, Input, Manifest string
	Metrics                      *agent.Metrics `json:",omitempty"`
	TurnObserved                 bool
}

func (s *DB) Attempts(ctx context.Context, id string) ([]Attempt, error) {
	return s.attempts(ctx, s.db, id)
}
func (s *DB) attempts(ctx context.Context, src snapshotReader, id string) ([]Attempt, error) {
	if !domain.Digest(id) {
		return nil, domain.ErrInvalid
	}
	rows, e := src.QueryContext(ctx, s.bind(`SELECT a.epoch,a.started,a.node,a.state,a.input_hash,a.manifest,COALESCE(s.data,'')
 FROM attempts a LEFT JOIN sessions s ON s.run_id=a.run_id AND s.epoch=a.epoch WHERE a.run_id=? ORDER BY a.epoch`), id)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	history := []Attempt{}
	for rows.Next() {
		var a Attempt
		var data string
		if e = rows.Scan(&a.Epoch, &a.Started, &a.Node, &a.State, &a.Input, &a.Manifest, &data); e != nil {
			return nil, e
		}
		if a.Epoch != int64(len(history)+1) || !domain.Digest(a.Input) || !domain.ID(a.Node) || !domain.ID(a.State) || a.Manifest != "" && !domain.Digest(a.Manifest) {
			return nil, domain.ErrCorrupt
		}
		if data != "" {
			var v agent.Session
			if domain.Strict([]byte(data), &v) != nil || !v.Scope.Valid() || v.Scope.Run != id || v.Scope.Role != a.Node || v.Scope.Epoch != a.Epoch || v.Scope.Input != a.Input || !domain.ID(v.Thread) || !domain.ID(v.Provider) || v.Turn != "" && !domain.ID(v.Turn) {
				return nil, domain.ErrCorrupt
			}
			a.Metrics = v.Metrics
			a.TurnObserved = v.Turn != ""
		}
		history = append(history, a)
	}
	return history, rows.Err()
}
func (a Attempt) expect(r *Run) artifacts.Manifest {
	schema := a.Node + ".v1"
	for _, n := range r.Workflow.Nodes {
		if n.ID == a.Node && n.Emits != "" {
			schema = n.Emits
			break
		}
	}
	return artifacts.Manifest{Run: r.ID, Node: a.Node, Epoch: a.Epoch, Input: a.Input, Schema: schema}
}
func (s *DB) ReadAttempt(ctx context.Context, r *Run, node string, epoch int64, objects artifacts.Store) (artifacts.Bundle, error) {
	if r == nil || !domain.ID(node) || epoch < 1 || epoch > r.Epoch || objects == nil {
		return nil, domain.ErrInvalid
	}
	history, e := s.Attempts(ctx, r.ID)
	if e != nil {
		return nil, e
	}
	if epoch > int64(len(history)) {
		return nil, domain.ErrCorrupt
	}
	a := history[epoch-1]
	if a.Node != node || a.Manifest == "" || a.State == "running" {
		return nil, domain.ErrInvalid
	}
	return a.Read(ctx, r, objects)
}

// Read revalidates a single entry from a checked history. Each manifest
// binds run, node, epoch and input independently of the database snapshot.
func (a Attempt) Read(ctx context.Context, r *Run, objects artifacts.Store) (artifacts.Bundle, error) {
	if r == nil || objects == nil || a.Epoch < 1 || a.Epoch > r.Epoch || !domain.Digest(a.Manifest) || a.State == "running" {
		return nil, domain.ErrInvalid
	}
	return artifacts.Read(ctx, objects, a.Manifest, a.expect(r))
}
