package store

import (
	"errors"
	"github.com/obahamondev/Minka/internal/domain"
	"testing"
	"time"
)

func TestPollFences(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	policy := domain.Key("scope")
	l, e := s.StartPoll(ctx, "a", policy, "")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.StartPoll(ctx, "a", policy, ""); !errors.Is(e, domain.ErrBusy) {
		t.Fatal("overlap", e)
	}
	if e = s.PinBinding(ctx, "a", domain.Key("different")); !errors.Is(e, domain.ErrDenied) {
		t.Fatal("scope changed", e)
	}
	if _, e = s.db.Exec("UPDATE tracker_bindings SET expires=0"); e != nil {
		t.Fatal(e)
	}
	current, e := s.StartPoll(ctx, "a", policy, "")
	if e != nil || current.Epoch <= l.Epoch {
		t.Fatal(e)
	}
	if e = s.FinishPoll(ctx, l, "2", 0); !errors.Is(e, domain.ErrStale) {
		t.Fatal("stale advance", e)
	}
	if e = s.FinishPoll(ctx, current, "2", 0); e != nil {
		t.Fatal(e)
	}
	if _, e = s.StartPoll(ctx, "a", policy, "3"); !errors.Is(e, domain.ErrStale) {
		t.Fatal("cursor skipped", e)
	}
	current, e = s.StartPoll(ctx, "a", policy, "")
	if e != nil || current.Cursor != "2" {
		t.Fatal(e)
	}
	if e = s.FinishPoll(ctx, current, "2", time.Minute); e != nil {
		t.Fatal(e)
	}
	if _, e = s.StartPoll(ctx, "a", policy, ""); !errors.Is(e, domain.ErrWait) {
		t.Fatal("ignored backoff", e)
	}
	if _, e = s.StartPoll(ctx, "b", policy, ""); e != nil {
		t.Fatal("unrelated binding", e)
	}
}
func TestV3BindingUpgrade(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	admit(t, s)
	i, _, p := seed(t)
	if e := s.PinBinding(ctx, i.Binding, domain.Key("new")); !errors.Is(e, domain.ErrDenied) {
		t.Fatal("changed scope", e)
	}
	if e := s.PinBinding(ctx, i.Binding, p.Policy); e != nil {
		t.Fatal(e)
	}
}
