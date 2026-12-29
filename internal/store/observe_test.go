package store

import (
	"errors"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
)

func TestObserveSeparatesRevisionFromTicket(t *testing.T) {
	ctx := t.Context()
	db := database(t)
	item, w, p := seed(t)
	w.Defaults.Budget.Spend = 1
	first, e := db.Admit(ctx, item, "original", w, p)
	if e != nil {
		t.Fatal(e)
	}
	l := claim(t, db, first.ID)
	cost := int64(1200)
	if e = db.ReserveCost(ctx, l, &cost); e != nil {
		t.Fatal(e)
	}
	ok(t, db, l)
	before, e := db.Observe(ctx, first.ID, item, p, w.Hash())
	if e != nil || len(before.Attempts) != 1 || before.Budget.SettledCostMicros != nil || before.Budget.ReservedCostMicros != cost {
		t.Fatal("reservation", e)
	}
	if e = db.SettleCost(ctx, l.Key(), cost, domain.Key("synthetic receipt")); e != nil {
		t.Fatal(e)
	}
	next := item
	next.Revision = "r2"
	next.Updated = next.Updated.Add(time.Minute)
	newer, e := db.Admit(ctx, next, "revised", w, p)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = db.Observe(ctx, newer.ID, item, p, w.Hash()); !errors.Is(e, domain.ErrDenied) {
		t.Fatal("wrong revision")
	}
	bad := p
	bad.Policy = domain.Key("other")
	if _, e = db.Observe(ctx, newer.ID, next, bad, w.Hash()); !errors.Is(e, domain.ErrDenied) {
		t.Fatal("wrong policy")
	}
	now, e := db.Observe(ctx, newer.ID, next, p, w.Hash())
	if e != nil || now.Budget.Revisions != 2 || now.Budget.SettledCostMicros == nil || *now.Budget.SettledCostMicros != cost || now.Budget.ReservedCostMicros != 0 || len(now.Attempts) != 0 || len(now.Events) != 1 {
		t.Fatal("double-counted", e)
	}
	if _, e = db.db.Exec("UPDATE state_events SET version=99 WHERE run_id=?", newer.ID); e != nil {
		t.Fatal(e)
	}
	if _, e = db.Observe(ctx, newer.ID, next, p, w.Hash()); !errors.Is(e, domain.ErrCorrupt) {
		t.Fatal("accepted event gap")
	}
}
