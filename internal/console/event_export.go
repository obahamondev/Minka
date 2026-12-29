package console

import (
	"slices"
	"strings"

	"github.com/obahamondev/Minka/internal/domain"
)

// A deterministic alert classification of public control events. This is
// distinct from a provider log level or a statement about a root cause.
func eventLevel(kind, state string) string {
	tokens := strings.FieldsFunc(kind+"_"+state, func(c rune) bool { return c == '_' || c == '.' || c == '-' })
	for _, s := range tokens {
		switch s {
		case "error", "errors", "fatal", "failed", "failure", "denied", "corrupt":
			return "error"
		}
	}
	for _, s := range tokens {
		switch s {
		case "warning", "warn", "expired", "blocked", "rejected", "unknown", "reconcile", "interrupted", "unavailable", "unresolved", "limited", "exhausted", "unverified", "cancelled", "canceled", "revoked", "superseded", "stale":
			return "warn"
		}
	}
	return "info"
}

// Only operator-visible, typed events can leave a reviewed page. Caller
// supplies IDs and a scoped cursor, never text or pre-serialized log records.
// The command transaction rechecks membership before an idempotent replay.
func exportTimeline(q *request) (any, error) {
	var v struct {
		Through   string  `json:"through"`
		Sequences []int64 `json:"sequences"`
	}
	if q.decode(&v) != nil || v.Through == "" || len(v.Sequences) < 1 || len(v.Sequences) > 128 || !slices.IsSorted(v.Sequences) {
		return nil, domain.ErrInvalid
	}
	end, err := q.parseCursor(v.Through)
	if err != nil || end < 1 {
		return nil, errCursor
	}
	start := max(int64(0), end-128)
	events, err := q.eventBatch(start)
	if err != nil {
		return nil, err
	}
	if int64(len(events)) < end-start {
		return nil, errCursor
	}
	batch := make([]object, 0, len(v.Sequences))
	last := start
	for _, seq := range v.Sequences {
		if seq <= last || seq > end {
			return nil, domain.ErrInvalid
		}
		e := events[seq-start-1]
		if e.Workspace != q.w || e.Project != q.p || e.Sequence != seq || !domain.Digest(e.Subject) || !domain.ID(e.Kind) || !domain.ID(e.Phase) || !domain.ID(e.State) {
			return nil, domain.ErrCorrupt
		}
		// Exclude actor identifiers, ticket text, raw logs and provider payloads.
		batch = append(batch, object{"sequence": seq, "ticket": e.Ticket, "revision": e.Revision, "kind": e.Kind, "phase": e.Phase,
			"state": e.State, "level": e.Level, "occurred": e.Occurred, "subject": e.Subject})
		last = seq
	}
	payload := object{"format": "minka.events.v1", "workspace": q.w, "project": q.p, "through": v.Through, "events": batch}
	return object{"payload": payload, "digest": domain.Key("timeline.export.v1", payload)}, nil
}
