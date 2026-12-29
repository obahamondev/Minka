package store

import (
	"errors"
	"github.com/obahamondev/Minka/internal/domain"
	"testing"
)

func TestLeaseRecheck(t *testing.T) {
	db, ctx := database(t), t.Context()
	id := admit(t, db)
	l := claim(t, db, id)
	if e := db.ValidateLease(ctx, l); e != nil {
		t.Fatal(e)
	}
	r, e := db.Load(ctx, id)
	if e != nil || r.Version != l.Run.Version || r.LeaseUntil != l.Run.LeaseUntil {
		t.Fatal("recheck mutated reservation", e)
	}
	forged := l
	forged.Input = domain.Key("different")
	if e = db.ValidateLease(ctx, forged); !errors.Is(e, domain.ErrStale) {
		t.Fatal("input", e)
	}
	if e = db.Cancel(ctx, id); e != nil {
		t.Fatal(e)
	}
	if e = db.ValidateLease(ctx, l); !errors.Is(e, domain.ErrStale) {
		t.Fatal("canceled lease", e)
	}
}
