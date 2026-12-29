package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/obahamondev/Minka/internal/agent"
	"github.com/obahamondev/Minka/internal/domain"
)

// SaveSession stores identifiers only. Provider-side history and credentials
// are never copied into the controller.
func (s *DB) SaveSession(ctx context.Context, l Lease, v agent.Session) error {
	if l.Run == nil || l.Node.Kind != "agent" || v.Provider != l.Node.Provider || !v.Scope.Valid() || v.Scope.Run != l.Run.ID || v.Scope.Epoch != l.Epoch || v.Scope.Role != l.Node.ID || v.Scope.Input != l.Input || v.Scope.Policy != l.Run.Profile.Policy || !domain.ID(v.Thread) || !domain.ID(v.Provider) || v.Turn != "" && !domain.ID(v.Turn) {
		return domain.ErrStale
	}
	raw, e := json.Marshal(v)
	if e != nil || domain.Sensitive(raw) {
		return domain.ErrDenied
	}
	return s.write(ctx, func(t *transaction) error {
		// thread/start is acknowledged before the prompt is sent. A canceled
		// or expired grant cannot authorize turn/start after a slow handshake.
		if v.Turn == "" {
			if e := t.validateLease(l); e != nil {
				return e
			}
		}
		r, e := t.check(l.Run.ID, l.Node.ID, l.Epoch)
		if e != nil {
			return e
		}
		n, e := r.Next()
		if e != nil || n.Provider != v.Provider || n.Kind != "agent" || n.ID != l.Node.ID {
			return domain.ErrDenied
		}
		if r.Records[l.Node.ID].Input != v.Scope.Input || r.Profile.Policy != v.Scope.Policy {
			return domain.ErrStale
		}
		var prior string
		e = t.row("SELECT data FROM sessions WHERE run_id=? AND epoch=?", r.ID, l.Epoch).Scan(&prior)
		if e == nil {
			var old agent.Session
			if json.Unmarshal([]byte(prior), &old) != nil || old.Scope != v.Scope || old.Provider != v.Provider || old.Thread != v.Thread || old.Turn != "" && old.Turn != v.Turn {
				return domain.ErrStale
			}
			if prior == string(raw) {
				return nil
			}
		} else if !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		if e = t.exec("INSERT INTO sessions VALUES(?,?,?,?,?) ON CONFLICT(run_id,epoch) DO UPDATE SET data=excluded.data", r.ID, l.Epoch, v.Provider, v.Thread, string(raw)); e != nil {
			return e
		}
		return t.save(r, l.Node.ID, "session_checkpoint")
	})
}
func (s *DB) Session(ctx context.Context, l Lease) (*agent.Session, error) {
	var raw string
	e := s.db.QueryRowContext(ctx, s.bind("SELECT data FROM sessions WHERE run_id=? AND epoch=?"), l.Run.ID, l.Epoch).Scan(&raw)
	if errors.Is(e, sql.ErrNoRows) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	var v agent.Session
	if domain.Strict([]byte(raw), &v) != nil || v.Scope.Input != l.Input || v.Scope.Role != l.Node.ID || v.Scope.Epoch != l.Epoch || v.Scope.Run != l.Run.ID {
		return nil, domain.ErrStale
	}
	return &v, nil
}
