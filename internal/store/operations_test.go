package store

import (
	"database/sql"
	"errors"
	"github.com/obahamondev/Minka/internal/domain"
	"testing"
)

func TestOutboxAck(t *testing.T) {
	s := database(t)
	id := admit(t, s)
	ctx := t.Context()
	n, e := s.Take(ctx, "audit")
	if e != nil || n.Run != id || n.Event.Version != 1 {
		t.Fatal(e)
	}
	if _, e = s.Take(ctx, "audit"); !errors.Is(e, sql.ErrNoRows) {
		t.Fatal("repeated uncertain write")
	}
	for range 2 {
		if e = s.Acknowledge(ctx, n.Key, domain.Key("proof")); e != nil {
			t.Fatal(e)
		}
	}
	if e = s.Acknowledge(ctx, n.Key, domain.Key("another")); !errors.Is(e, domain.ErrConflict) {
		t.Fatal(e)
	}
}
func TestCostHold(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	i, w, p := seed(t)
	w.Defaults.Budget.Spend = 1
	a, e := s.Admit(ctx, i, "a", w, p)
	if e != nil {
		t.Fatal(e)
	}
	l := claim(t, s, a.ID)
	quote := int64(1_000_001)
	if e = s.ReserveCost(ctx, l, nil); !errors.Is(e, domain.ErrBudget) {
		t.Fatal(e)
	}
	if e = s.ReserveCost(ctx, l, &quote); !errors.Is(e, domain.ErrBudget) {
		t.Fatal(e)
	}
	quote = 800000
	for range 2 {
		if e = s.ReserveCost(ctx, l, &quote); e != nil {
			t.Fatal(e)
		}
	}
	if e = s.SettleCost(ctx, l.Key(), 900000, domain.Key("receipt")); e != nil {
		t.Fatal(e)
	}
	r, e := s.Load(ctx, a.ID)
	if e != nil || r.Usage.SpentMicros != 900000 || r.Usage.ReservedMicros != 0 || r.State != "blocked" {
		t.Fatal(e)
	}
}
