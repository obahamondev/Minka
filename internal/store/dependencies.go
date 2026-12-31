package store

import (
	"database/sql"
	"errors"
	"github.com/obahamondev/Minka/internal/domain"
)

// Verify the reachable graph when a previously missing blocker arrives.
// Unknown nodes are parked by the admission check. Scope cannot change.
func (t *transaction) validateLinks(item domain.Item) error {
	active, seen := map[string]bool{}, map[string]bool{}
	var walk func(domain.Item) error
	walk = func(current domain.Item) error {
		id := current.Ref.Key()
		if active[id] {
			return domain.ErrInvalid
		}
		if seen[id] {
			return nil
		}
		if len(seen) >= 256 {
			return domain.ErrBudget
		}
		active[id] = true
		seen[id] = true
		for _, link := range current.BlockedBy {
			if active[link.Key()] {
				return domain.ErrInvalid
			}
			dep, e := decode(t.row("SELECT r.snapshot FROM work_items w JOIN runs r ON w.current_run=r.id WHERE w.item_id=?", link.Key()))
			if errors.Is(e, sql.ErrNoRows) {
				continue
			}
			if e != nil {
				return e
			}
			if dep.Item.Project != item.Project {
				return domain.ErrDenied
			}
			if e = walk(dep.Item); e != nil {
				return e
			}
		}
		delete(active, id)
		return nil
	}
	return walk(item)
}
