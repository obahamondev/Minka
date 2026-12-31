package store

import (
	"errors"
	"github.com/obahamondev/Minka/internal/domain"
	"testing"
	"time"
)

func TestArrivalCycleAndRevocation(t *testing.T) {
	ctx := t.Context()
	s := database(t)
	a, w, p := seed(t)
	b := a
	b.Native = "18"
	a.BlockedBy = []domain.Ref{b.Ref}
	parent, e := s.Admit(ctx, a, "first", w, p)
	if e != nil || parent.State != "waiting" {
		t.Fatal(e)
	}
	b.BlockedBy = []domain.Ref{a.Ref}
	if _, e = s.Admit(ctx, b, "cycle", w, p); !errors.Is(e, domain.ErrInvalid) {
		t.Fatal(e)
	}
	b.BlockedBy = nil
	item, e := s.Admit(ctx, b, "second", w, p)
	if e != nil {
		t.Fatal(e)
	}
	l := claim(t, s, item.ID)
	if e = s.Revoke(ctx, p.Policy); e != nil {
		t.Fatal(e)
	}
	if e = s.Renew(ctx, l, time.Minute); !errors.Is(e, domain.ErrStale) {
		t.Fatal(e)
	}
	for _, id := range []string{parent.ID, item.ID} {
		r, e := s.Load(ctx, id)
		if e != nil || r.State != "revoked" {
			t.Fatal(e)
		}
	}
}
func TestSpendAndDeadline(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	id := admit(t, s)
	if _, e := s.db.Exec("UPDATE runs SET snapshot=json_set(snapshot,'$.Deadline',0)"); e != nil {
		t.Fatal(e)
	}
	if l, e := s.Claim(ctx, id, time.Minute); e != nil || l != nil {
		t.Fatal(e)
	}
	r, e := s.Load(ctx, id)
	if e != nil || r.State != "blocked" || r.Reason != "deadline" {
		t.Fatal(e)
	}
}
