package store

import (
	"errors"
	"github.com/obahamondev/Minka/internal/domain"
	"testing"
	"time"
)

func TestRevisionBudget(t *testing.T) {
	ctx := t.Context()
	s := database(t)
	i, w, p := seed(t)
	limit := int64(9)
	w.Defaults.Budget.Tokens = &limit
	w.Defaults.Budget.Spend = 1
	a, e := s.Admit(ctx, i, "first", w, p)
	if e != nil {
		t.Fatal(e)
	}
	pending := claim(t, s, a.ID)
	first := int64(800000)
	if e = s.ReserveCost(ctx, pending, &first); e != nil {
		t.Fatal(e)
	}
	ok(t, s, pending)
	ok(t, s, claim(t, s, a.ID))
	i.Revision = "r2"
	i.Updated = i.Updated.Add(time.Minute)
	next, e := s.Admit(ctx, i, "second", w, p)
	if e != nil {
		t.Fatal(e)
	}
	l := claim(t, s, next.ID)
	second := int64(200001)
	if e = s.ReserveCost(ctx, l, &second); !errors.Is(e, domain.ErrBudget) {
		t.Fatal("old hold ignored", e)
	}
	if e = s.SettleCost(ctx, pending.Key(), first, domain.Key("previous usage")); e != nil {
		t.Fatal(e)
	}
	if e = s.ReserveCost(ctx, l, &second); !errors.Is(e, domain.ErrBudget) {
		t.Fatal("prior cost ignored", e)
	}
	second--
	if e = s.ReserveCost(ctx, l, &second); e != nil {
		t.Fatal(e)
	}
	ok(t, s, l)
	tri := claim(t, s, next.ID)
	if tri.RemainingTokens == nil || *tri.RemainingTokens != 5 {
		t.Fatal("limit reset on revision")
	}
	ok(t, s, tri)
	spec := claim(t, s, next.ID)
	if spec.RemainingTokens == nil || *spec.RemainingTokens != 1 {
		t.Fatal("incorrect remainder")
	}
	ok(t, s, spec)
	r, e := s.Load(ctx, next.ID)
	if e != nil || r.State != "blocked" || r.Reason != "token_budget" {
		t.Fatal("overspend", e)
	}
	totals, e := s.Budget(ctx, i.Ref)
	if e != nil || totals.Revisions != 2 || totals.ReservedTurns != 3 || *totals.ObservedTokens != 12 || totals.SettledCostMicros == nil || *totals.SettledCostMicros != first || totals.ReservedCostMicros != second || totals.UnsettledOperations != 1 {
		t.Fatal(totals, e)
	}
}
func TestInterruptedUsageCarried(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	i, w, p := seed(t)
	limit := int64(100)
	w.Defaults.Budget.Tokens = &limit
	a, e := s.Admit(ctx, i, "first", w, p)
	if e != nil {
		t.Fatal(e)
	}
	ok(t, s, claim(t, s, a.ID))
	_ = claim(t, s, a.ID)
	i.Revision = "r2"
	i.Updated = i.Updated.Add(time.Minute)
	next, e := s.Admit(ctx, i, "update", w, p)
	if e != nil {
		t.Fatal(e)
	}
	ok(t, s, claim(t, s, next.ID))
	if l, e := s.Claim(ctx, next.ID, time.Minute); e != nil || l != nil {
		t.Fatal("unmetered provider retried", e)
	}
	totals, e := s.Budget(ctx, i.Ref)
	if e != nil || !totals.UnknownUsage || totals.ObservedTokens != nil || totals.ReservedTurns != 1 {
		t.Fatal(totals, e)
	}
}
