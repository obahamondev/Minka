package store

import (
	"context"
	"github.com/obahamondev/Minka/internal/domain"
)

// Watch is a public identity, never an authorization. A matching notice
// queues a new inspection. It cannot approve, merge or assert success.
type Watch struct {
	Binding, Scope, Head, Environment string
	Pull                              int
}

func (w Watch) valid(node string) bool {
	if !domain.ID(w.Binding) || !domain.Digest(w.Scope) || !domain.SHA(w.Head) {
		return false
	}
	switch node {
	case "ci":
		return w.Pull >= 0 && w.Environment == ""
	case "merge":
		return w.Pull > 0 && w.Environment == ""
	case "post_merge_ci", "build":
		return w.Pull == 0 && w.Environment == ""
	case "verify_staging":
		return w.Pull == 0 && w.Environment == "staging"
	case "verify_production", "verify_rollback":
		return w.Pull == 0 && w.Environment == "production"
	}
	return false
}

type Signal struct {
	Watch
	Kind, Delivery, Digest string
}

func (s Signal) valid() bool {
	if !domain.Digest(s.Digest) || !domain.ID(s.Delivery) {
		return false
	}
	switch s.Kind {
	case "review":
		return s.Pull > 0 && s.Watch.valid("ci")
	case "checks":
		return s.Watch.valid("post_merge_ci")
	case "deployment":
		return s.Watch.valid("verify_staging") || s.Watch.valid("verify_production")
	}
	return false
}
func (s Signal) matchesNode(node string, w Watch) bool {
	if s.Kind == "review" && node == "ci" && w.Pull == 0 {
		w.Pull = s.Pull
	}
	return s.matches(w)
}
func (s Signal) matches(w Watch) bool {
	return s.Binding == w.Binding && s.Scope == w.Scope && s.Head == w.Head && s.Environment == w.Environment && (s.Kind == "checks" || s.Pull == w.Pull)
}

// Notify must receive an authenticated, normalized signal. No agent is
// acquired and no provider payload is persisted.
func (s *DB) Notify(ctx context.Context, v Signal) (int, error) {
	if !v.valid() {
		return 0, domain.ErrInvalid
	}
	count := 0
	e := s.write(ctx, func(t *transaction) error {
		_, dup, err := t.inbox("signal:"+v.Binding, v.Delivery, domain.Key(v), domain.Key(v.Watch))
		if err != nil || dup {
			return err
		}
		// GitHub signs the body. Also fence a replay with a replaced delivery header.
		_, dup, err = t.inbox("signal-body:"+v.Binding, v.Digest, domain.Key(v.Watch, v.Kind), domain.Key(v.Watch))
		if err != nil || dup {
			return err
		}
		head := "json_extract(snapshot,'$.Wait.Watch.Head')"
		if t.pg {
			head = "snapshot::jsonb->'Wait'->'Watch'->>'Head'"
		}
		rows, err := t.tx.QueryContext(ctx, t.bind("SELECT id FROM runs WHERE state='waiting' AND "+head+"=? ORDER BY id LIMIT 101"), v.Head)
		if err != nil {
			return err
		}
		var ids []string
		for rows.Next() {
			var id string
			if err = rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, id)
		}
		rows.Close()
		if err = rows.Err(); err != nil {
			return err
		}
		if len(ids) > 100 {
			return domain.ErrBudget
		}
		for _, id := range ids {
			r, e := t.load(id)
			if e != nil {
				return e
			}
			w := r.Wait
			if w == nil || w.Watch == nil || w.Kind != "source_signal" || w.Expires <= t.now || !w.Watch.valid(w.Node) || !v.matchesNode(w.Node, *w.Watch) {
				continue
			}
			r.Wait = nil
			r.State, r.Reason = "queued", ""
			if e = t.save(r, w.Node, "signal_received"); e != nil {
				return e
			}
			count++
		}
		return nil
	})
	if e != nil {
		return 0, e
	}
	return count, nil
}
