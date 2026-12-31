package store

import (
	"context"
	"crypto/sha256"
	"strings"
	"sync"

	"github.com/obahamondev/Minka/internal/domain"
)

// StageBinding is built after authorization from the immutable revision.
// A bare run ID cannot be used to obtain a stage.
type StageBinding struct {
	ID       string
	Item     domain.Item
	Profile  Profile
	Workflow string
}

// Stage holds only display fields. Budgets, decisions, histories and commands
// must read their own source of truth and never use this projection.
type Stage struct {
	Node, State string
	Version     int64
	Routed      bool
}

func (r *Run) Stage() Stage {
	out := Stage{Node: r.Active, State: r.State, Version: r.Version, Routed: r.Route != ""}
	if out.Node == "" && r.Wait != nil {
		out.Node = r.Wait.Node
	}
	if out.Node == "" {
		out.Node = "intake"
		for _, n := range r.Nodes() {
			if !n.Active() {
				continue
			}
			out.Node = n.ID
			if r.Records[n.ID].State != "succeeded" {
				break
			}
		}
	}
	return out
}

type stageKey struct {
	binding  string
	snapshot [sha256.Size]byte
}

// StageCache is per controller and bounded. It retains neither snapshots,
// titles, owners, workflow payloads nor permissions. A hit requires both a
// fresh read of identical ledger bytes and the caller's full expected binding.
// Its zero value is ready for use. A nil cache disables reuse.
type StageCache struct {
	mu      sync.Mutex
	entries map[stageKey]Stage
	ring    []stageKey
	next    int
}

const stageCapacity = 4096

func (c *StageCache) find(key stageKey) (Stage, bool) {
	if c == nil {
		return Stage{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.entries[key]
	return v, ok
}

func (c *StageCache) remember(key stageKey, v Stage) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[stageKey]Stage)
	}
	if _, ok := c.entries[key]; ok {
		return
	}
	if len(c.ring) == stageCapacity {
		delete(c.entries, c.ring[c.next])
		c.ring[c.next] = key
		c.next = (c.next + 1) % stageCapacity
	} else {
		c.ring = append(c.ring, key)
	}
	c.entries[key] = v
}

// ProjectStages reads one bounded page in one SQL statement, in either
// dialect. Any missing, swapped or corrupted run invalidates the whole page.
func (s *DB) ProjectStages(ctx context.Context, want []StageBinding, cache *StageCache) (map[string]Stage, error) {
	if len(want) == 0 || len(want) > 100 {
		return nil, domain.ErrInvalid
	}
	args := make([]any, 0, len(want))
	expected := make(map[string]string, len(want))
	for _, b := range want {
		if !domain.Digest(b.ID) || !domain.Digest(b.Workflow) || !b.Profile.Valid() || b.Item.Validate() != nil ||
			b.Profile.Project != b.Item.Project || expected[b.ID] != "" {
			return nil, domain.ErrInvalid
		}
		args = append(args, b.ID)
		expected[b.ID] = domain.Key(b)
	}
	rows, err := s.db.QueryContext(ctx, s.bind("SELECT id,version,state,snapshot FROM runs WHERE id IN (?"+strings.Repeat(",?", len(args)-1)+")"), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]Stage, len(want))
	for rows.Next() {
		var id, state string
		var version int64
		var raw []byte
		if err := rows.Scan(&id, &version, &state, &raw); err != nil {
			return nil, err
		}
		if expected[id] == "" {
			return nil, domain.ErrCorrupt
		}
		key := stageKey{binding: expected[id], snapshot: sha256.Sum256(raw)}
		v, ok := cache.find(key)
		if !ok {
			r, err := decodeSnapshot(raw)
			if err != nil {
				return nil, err
			}
			if r.Version < 1 || r.ID != id || domain.Key(StageBinding{ID: r.ID, Item: r.Item, Profile: r.Profile, Workflow: r.Workflow.Hash()}) != key.binding {
				return nil, domain.ErrCorrupt
			}
			v = r.Stage()
			if !domain.ID(v.Node) || !domain.ID(v.State) {
				return nil, domain.ErrCorrupt
			}
			cache.remember(key, v)
		}
		if v.State != state || v.Version != version {
			return nil, domain.ErrCorrupt
		}
		out[id] = v
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) != len(want) {
		return nil, domain.ErrCorrupt
	}
	return out, nil
}
