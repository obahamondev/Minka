package store

import (
	"context"
	"database/sql"

	"github.com/obahamondev/Minka/internal/domain"
)

// Observation joins a single revision to ticket-wide accounting. This is a
// private store view. API handlers must project only explicitly public fields.
type Observation struct {
	Run      *Run
	Events   []Event
	Attempts []Attempt
	Budget   TicketBudget
}

// Observe checks the binding selected by the authenticated caller, then reads
// from a consistent snapshot. A caller cannot supply a run ID alone to select
// a different tenant, source revision, policy or workflow.
func (s *DB) Observe(ctx context.Context, id string, item domain.Item, profile Profile, workflowDigest string) (Observation, error) {
	var out Observation
	if !domain.Digest(id) || item.Validate() != nil || !profile.Valid() || !domain.Digest(workflowDigest) {
		return out, domain.ErrInvalid
	}
	opt := &sql.TxOptions{ReadOnly: true}
	if s.pg {
		opt.Isolation = sql.LevelRepeatableRead
	}
	tx, e := s.db.BeginTx(ctx, opt)
	if e != nil {
		return out, e
	}
	defer tx.Rollback()
	r, e := decode(tx.QueryRowContext(ctx, s.bind("SELECT snapshot FROM runs WHERE id=?"), id))
	if e != nil {
		return out, e
	}
	if r.ID != id || r.Profile != profile || domain.Key(r.Item) != domain.Key(item) || r.Workflow.Hash() != workflowDigest {
		return out, domain.ErrDenied
	}
	if r.Version < 1 || r.Epoch < 0 {
		return out, domain.ErrCorrupt
	}
	if r.Version > 4096 || r.Epoch > 512 {
		return out, domain.ErrBudget
	}
	events, e := s.events(ctx, tx, id)
	if e != nil {
		return out, e
	}
	if int64(len(events)) != r.Version {
		return out, domain.ErrCorrupt
	}
	var last int64
	for i, v := range events {
		if v.Seq <= last || v.Version != int64(i+1) || v.Epoch < 0 || v.Epoch > r.Epoch || !domain.ID(v.State) || !domain.ID(v.Event) || v.Node != "" && !domain.ID(v.Node) {
			return out, domain.ErrCorrupt
		}
		last = v.Seq
	}
	if events[len(events)-1].State != r.State {
		return out, domain.ErrCorrupt
	}
	attempts, e := s.attempts(ctx, tx, id)
	if e != nil {
		return out, e
	}
	if int64(len(attempts)) != r.Epoch {
		return out, domain.ErrCorrupt
	}
	budget, e := s.budget(ctx, tx, item.Ref)
	if e != nil {
		return out, e
	}
	if e = tx.Commit(); e != nil {
		return out, e
	}
	return Observation{r, events, attempts, budget}, nil
}
