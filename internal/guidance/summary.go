package guidance

import (
	"regexp"
	"slices"

	"github.com/obahamondev/Minka/internal/domain"
)

type Range struct {
	LowSeconds  int64  `json:"low_seconds"`
	HighSeconds int64  `json:"high_seconds"`
	Source      string `json:"source"`
}

// Usage is a ticket-wide cumulative snapshot from the normalized ledger.
// Token subcounts and billable amounts are not inferred from elapsed time.
type Usage struct {
	Source          string `json:"source"`
	Tariff          string `json:"tariff,omitempty"`
	Tokens          *int64 `json:"tokens"`
	SettledMicros   *int64 `json:"settled_usd_micros"`
	EstimatedMicros *int64 `json:"estimated_usd_micros"`
}

// Event is a projection from trusted records, never a raw transcript. Only
// classify records after filtering the workspace, project, ticket and revision.
// Origin permits an additional check when adapting a mixed event source.
type Event struct {
	Origin   *Scope `json:"origin,omitempty"`
	Seq      int64  `json:"seq"`
	Kind     string `json:"kind"`
	Phase    string `json:"phase"`
	State    string `json:"state"`
	Blocker  string `json:"blocker,omitempty"`
	Next     string `json:"next,omitempty"`
	Evidence string `json:"evidence,omitempty"`
	Usage    *Usage `json:"usage,omitempty"`
	ETA      *Range `json:"eta,omitempty"`
}

type Progress struct {
	Seq      int64  `json:"seq"`
	Phase    string `json:"phase"`
	State    string `json:"state"`
	Action   string `json:"action"`
	Blocker  string `json:"blocker,omitempty"`
	Next     string `json:"next,omitempty"`
	Evidence string `json:"evidence,omitempty"`
}

type Summary struct {
	Scope    Scope      `json:"scope"`
	CacheKey string     `json:"cache_key"`
	Sequence int64      `json:"sequence"`
	EventIDs []int64    `json:"event_ids"`
	Latest   *Progress  `json:"latest"`
	Phases   []Progress `json:"phases"`
	Usage    *Usage     `json:"usage"`
	UsageAt  int64      `json:"usage_at,omitempty"`
	ETA      *Range     `json:"eta"`
}

const MaxEvents = 256

var code = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,63}$`)

func label(s string) bool { return code.MatchString(s) && !domain.Sensitive([]byte(s)) }

func (e Event) valid() bool {
	switch e.Phase {
	case "intake", "triage", "spec", "implement", "qa_review", "build", "deploy":
	default:
		return false
	}
	if e.Seq < 1 || !label(e.Kind) || !label(e.State) || e.Blocker != "" && !label(e.Blocker) || e.Next != "" && !label(e.Next) {
		return false
	}
	if e.Evidence != "" && !domain.SHA(e.Evidence) && !domain.Digest(e.Evidence) {
		return false
	}
	if eta := e.ETA; eta != nil && (!label(eta.Source) || eta.LowSeconds < 0 || eta.HighSeconds < eta.LowSeconds) {
		return false
	}
	if u := e.Usage; u != nil {
		if !label(u.Source) || u.EstimatedMicros != nil && u.Tariff == "" || u.Tariff != "" && (!domain.ID(u.Tariff) || domain.Sensitive([]byte(u.Tariff))) {
			return false
		}
		for _, n := range []*int64{u.Tokens, u.SettledMicros, u.EstimatedMicros} {
			if n != nil && *n < 0 {
				return false
			}
		}
	}
	return true
}

func copyValue[T any](src *T) *T {
	if src == nil {
		return nil
	}
	v := *src
	return &v
}

// Suggested reads follow from the observation only. A pending request may
// have expired by the time the viewer opens Inbox. Decisions always require
// a fresh lookup of the subject, permissions and expiry.
func suggestedRead(e Event) string {
	if e.Next != "" {
		return e.Next
	}
	switch e.Kind {
	case "review_requested", "manual_design_imported":
		return "inspect_inbox"
	case "review_decided":
		if e.State == "answered" {
			return "review_answer"
		}
		return "inspect_decision"
	case "review_superseded", "revision_recorded":
		return "inspect_revision"
	case "design_change_approved":
		return "inspect_design"
	case "issue_delivery":
		return "inspect_delivery"
	}
	return ""
}

// Summarize consumes one bounded window, in any order. A repeated sequence
// must describe exactly the same observation. Sequence gaps may belong to
// other tickets, so the source must reconcile missing records before use.
func Summarize(scope Scope, events []Event) (Summary, error) {
	if !scope.valid() {
		return Summary{}, domain.ErrInvalid
	}
	if len(events) > MaxEvents {
		return Summary{}, domain.ErrBudget
	}
	distinct := make(map[int64]Event, len(events))
	s := Summary{Scope: scope, EventIDs: []int64{}, Phases: []Progress{}}
	for _, e := range events {
		if e.Origin != nil && *e.Origin != scope {
			return Summary{}, domain.ErrDenied
		}
		if !e.valid() {
			return Summary{}, domain.ErrInvalid
		}
		e.Origin = nil // The scope is already pinned in the cache key.
		prior, ok := distinct[e.Seq]
		if ok && domain.Key(prior) != domain.Key(e) {
			return Summary{}, domain.ErrConflict
		}
		if !ok {
			s.EventIDs = append(s.EventIDs, e.Seq)
		}
		distinct[e.Seq] = e
	}
	slices.Sort(s.EventIDs)
	positions := map[string]int{}
	for _, id := range s.EventIDs {
		e := distinct[id]
		p := Progress{
			Seq: e.Seq, Phase: e.Phase, State: e.State, Action: e.Kind,
			Blocker: e.Blocker, Next: suggestedRead(e), Evidence: e.Evidence,
		}
		if pos, ok := positions[e.Phase]; ok {
			s.Phases[pos] = p
		} else {
			positions[e.Phase] = len(s.Phases)
			s.Phases = append(s.Phases, p)
		}
		s.Latest = &p
		s.Sequence = id
		// Only the newest event can assert a current ETA.
		s.ETA = copyValue(e.ETA)
		if u := e.Usage; u != nil {
			s.UsageAt = id
			s.Usage = &Usage{u.Source, u.Tariff, copyValue(u.Tokens), copyValue(u.SettledMicros), copyValue(u.EstimatedMicros)}
		}
	}
	s.CacheKey = domain.Key("guidance.summary.v2", scope, s.Sequence, distinct)
	return s, nil
}
