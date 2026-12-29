package store

import (
	"context"
	"github.com/obahamondev/Minka/internal/domain"
	"math"
)

// TicketBudget includes all revisions of the immutable tracker identity,
// including superseded runs and unresolved cost reservations. Per-attempt
// receipts and counters remain owned by the run that consumed the budget.
type TicketBudget struct {
	Ticket                                      string
	Revisions, ReservedTurns, Attempts, Reworks int
	ObservedTokens, SettledCostMicros           *int64
	ReservedCostMicros, UnsettledOperations     int64
	UnknownUsage, QuotaStopped                  bool
}

func (s *DB) Budget(ctx context.Context, ref domain.Ref) (TicketBudget, error) {
	return s.budget(ctx, s.db, ref)
}

func (s *DB) budget(ctx context.Context, src snapshotReader, ref domain.Ref) (TicketBudget, error) {
	var out TicketBudget
	if !ref.Valid() {
		return out, domain.ErrInvalid
	}
	out.Ticket = ref.Key()
	pick := "json_extract(r.snapshot,'$.Usage')"
	if s.pg {
		pick = "(r.snapshot::jsonb->'Usage')::text"
	}
	// One statement sees a consistent set of revisions. Allocation and spending
	// call this while holding the same control-plane lock as the following write.
	q := "SELECT " + pick + `,(SELECT COUNT(*) FROM cost_holds h WHERE h.run_id=r.id AND h.settled IS NOT NULL),
 (SELECT COUNT(*) FROM cost_holds h WHERE h.run_id=r.id AND h.settled IS NULL)
 FROM runs r WHERE r.item_id=?`
	rows, e := src.QueryContext(ctx, s.bind(q), out.Ticket)
	if e != nil {
		return out, e
	}
	defer rows.Close()
	var tokens, spent int64
	known, billed := false, false
	for rows.Next() {
		var raw string
		var settled, held int64
		if e = rows.Scan(&raw, &settled, &held); e != nil {
			return out, e
		}
		var u domain.Usage
		if domain.Strict([]byte(raw), &u) != nil || u.Turns < 0 || u.Attempts < 0 || u.Rework < 0 || u.ReservedMicros < 0 || u.SpentMicros < 0 || u.Turns > math.MaxInt-out.ReservedTurns || u.Attempts > math.MaxInt-out.Attempts || u.Rework > math.MaxInt-out.Reworks || u.ReservedMicros > math.MaxInt64-out.ReservedCostMicros || u.SpentMicros > math.MaxInt64-spent {
			return out, domain.ErrCorrupt
		}
		out.Revisions++
		out.ReservedTurns += u.Turns
		out.Attempts += u.Attempts
		out.Reworks += u.Rework
		out.UnknownUsage = out.UnknownUsage || u.Unknown
		out.QuotaStopped = out.QuotaStopped || u.QuotaStopped
		if u.Tokens != nil {
			if *u.Tokens < 0 || *u.Tokens > math.MaxInt64-tokens {
				return out, domain.ErrCorrupt
			}
			tokens += *u.Tokens
			known = true
		}
		out.UnsettledOperations += held
		out.ReservedCostMicros += u.ReservedMicros
		spent += u.SpentMicros
		billed = billed || settled > 0
	}
	if e = rows.Err(); e != nil {
		return out, e
	}
	if out.Revisions == 0 || spent > 0 && !billed {
		return out, domain.ErrCorrupt
	}
	if known && !out.UnknownUsage {
		out.ObservedTokens = &tokens
	}
	if billed {
		out.SettledCostMicros = &spent
	}
	return out, nil
}

func (b TicketBudget) available(limit int64) int64 {
	if limit < b.ReservedCostMicros {
		return -1
	}
	left := limit - b.ReservedCostMicros
	if b.SettledCostMicros != nil {
		left -= *b.SettledCostMicros
	}
	return left
}
func (b TicketBudget) meter() domain.Usage {
	return domain.Usage{Turns: b.ReservedTurns, Attempts: b.Attempts, Rework: b.Reworks, QuotaStopped: b.QuotaStopped, Tokens: b.ObservedTokens, Unknown: b.UnknownUsage}
}
