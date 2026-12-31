package guidance

import (
	"slices"
	"sync"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
)

// Reservation is supplied by a trusted scheduler after a quota reservation.
// A consumer must independently validate its scope and expiry before use.
type Reservation struct {
	Grant    string    `json:"grant"`
	Model    string    `json:"model"`
	Tokens   int       `json:"tokens"`
	Deadline time.Time `json:"deadline"`
}

// Job carries references only. A separately authorized reader can load the
// sanitized projection by digest. No prompt, executable or credential crosses
// this channel, and neither role has an execution or approval capability.
type Job struct {
	Scope       Scope       `json:"scope"`
	Role        string      `json:"role"`
	Source      string      `json:"source"`
	Key         string      `json:"key"`
	Sequence    int64       `json:"sequence"`
	Reservation Reservation `json:"reservation"`
}

// Hint permits choosing an existing alternative or citing observed facts.
// A model response cannot introduce numbers, commands or new status fields.
type Hint struct {
	Option   string  `json:"option,omitempty"`
	EventIDs []int64 `json:"event_ids,omitempty"`
}

type entry struct {
	job     Job
	options []string
	events  []int64
	hint    *Hint
}

// Advisor is optional. A nil, busy or full advisor always falls back to the
// caller's deterministic projection. Cache and pending work share a hard cap.
type Advisor struct {
	mu      sync.Mutex
	jobs    chan Job
	entries map[string]entry
}

const capacity = 32

func NewAdvisor() *Advisor {
	return &Advisor{jobs: make(chan Job, capacity), entries: make(map[string]entry)}
}

func (a *Advisor) Jobs() <-chan Job { return a.jobs }

func (a *Advisor) Guide(p Proposal, r Reservation) (Hint, bool) {
	// Select only from the fixed vocabulary emitted by Plan.
	allowed := []string{"keep_current_revision", "propose_new_revision", "explain_current_criteria", "ask_for_examples"}
	if len(p.Alternatives) == 0 || len(p.Alternatives) > len(allowed) {
		return Hint{}, false
	}
	for _, v := range p.Alternatives {
		if !slices.Contains(allowed, v) {
			return Hint{}, false
		}
	}
	return a.offer(Job{Scope: p.Scope, Role: "scope_guardian", Source: p.Digest, Reservation: r}, p.Alternatives, nil)
}

func (a *Advisor) Highlights(s Summary, r Reservation) (Hint, bool) {
	if len(s.EventIDs) == 0 || len(s.EventIDs) > MaxEvents || s.Sequence != s.EventIDs[len(s.EventIDs)-1] {
		return Hint{}, false
	}
	return a.offer(Job{Scope: s.Scope, Role: "status_summarizer", Source: s.CacheKey, Sequence: s.Sequence, Reservation: r}, nil, s.EventIDs)
}

func (a *Advisor) offer(j Job, options []string, events []int64) (Hint, bool) {
	if a == nil || !j.Scope.valid() || !domain.Digest(j.Source) || !a.mu.TryLock() {
		return Hint{}, false
	}
	defer a.mu.Unlock()
	r := j.Reservation
	now := time.Now()
	if !domain.Digest(r.Grant) || !domain.ID(r.Model) || domain.Sensitive([]byte(r.Model)) || r.Tokens < 1 || r.Tokens > 2048 || !r.Deadline.After(now) || r.Deadline.After(now.Add(15*time.Second)) {
		return Hint{}, false
	}
	j.Reservation.Deadline = r.Deadline.UTC()
	j.Key = domain.Key("guidance.job.v1", j.Scope, j.Role, j.Source, j.Sequence, r.Model)
	for k, v := range a.entries {
		if !v.job.Reservation.Deadline.After(now) {
			delete(a.entries, k)
		}
	}
	if prev, ok := a.entries[j.Key]; ok {
		if prev.hint == nil {
			return Hint{}, false
		}
		return Hint{prev.hint.Option, slices.Clone(prev.hint.EventIDs)}, true
	}
	if len(a.entries) < capacity {
		select {
		case a.jobs <- j:
			a.entries[j.Key] = entry{job: j, options: slices.Clone(options), events: slices.Clone(events)}
		default:
		}
	}
	return Hint{}, false
}

// Complete records one unexpired, source-bound selection in memory. Review
// attempts and model usage belong to the scheduler, outside this cache.
func (a *Advisor) Complete(j Job, h Hint) error {
	if a == nil {
		return domain.ErrStale
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	item, ok := a.entries[j.Key]
	if !ok || item.job != j || !j.Reservation.Deadline.After(time.Now()) || item.hint != nil {
		return domain.ErrStale
	}
	switch j.Role {
	case "scope_guardian":
		if !slices.Contains(item.options, h.Option) || len(h.EventIDs) > 0 {
			return domain.ErrDenied
		}
	case "status_summarizer":
		if h.Option != "" || len(h.EventIDs) < 1 || len(h.EventIDs) > 7 {
			return domain.ErrDenied
		}
		for i, id := range h.EventIDs {
			if id < 1 || !slices.Contains(item.events, id) || slices.Contains(h.EventIDs[:i], id) {
				return domain.ErrDenied
			}
		}
	default:
		return domain.ErrDenied
	}
	item.hint = &Hint{h.Option, slices.Clone(h.EventIDs)}
	a.entries[j.Key] = item
	return nil
}
