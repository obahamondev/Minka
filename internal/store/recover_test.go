package store

import (
	"errors"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/agent"
	"github.com/obahamondev/Minka/internal/domain"
)

func TestExpiredTurn(t *testing.T) {
	for _, path := range []string{"claim", "maintenance", "other-ticket"} {
		t.Run(path, func(t *testing.T) {
			s := database(t)
			ctx := t.Context()
			i, w, p := seed(t)
			w.Defaults.Budget.Attempts = 2
			a, e := s.Admit(ctx, i, "turn", w, p)
			if e != nil {
				t.Fatal(e)
			}
			ok(t, s, claim(t, s, a.ID))
			l := claim(t, s, a.ID)
			scope := agent.Scope{Run: a.ID, Role: l.Node.ID, Input: l.Input, Workspace: "isolated", Account: "test", Policy: p.Policy, Model: "test", Effort: "low", Epoch: l.Epoch}
			if e = s.SaveSession(ctx, l, agent.Session{Scope: scope, Provider: "codex", Thread: "before-turn"}); e != nil {
				t.Fatal(e)
			}
			if changes, e := s.Recover(ctx, 5); e != nil || len(changes) != 0 {
				t.Fatal(changes, e)
			}
			if _, e = s.db.Exec("UPDATE slots SET expires=0; UPDATE runs SET snapshot=json_set(snapshot,'$.LeaseUntil',0)"); e != nil {
				t.Fatal(e)
			}
			switch path {
			case "maintenance":
				if changes, e := s.Recover(ctx, 5); e != nil || len(changes) != 1 || changes[0].Reason != "unknown_turn" {
					t.Fatal(changes, e)
				}
			case "other-ticket":
				i.Native = "19"
				b, e := s.Admit(ctx, i, "other", w, p)
				if e != nil {
					t.Fatal(e)
				}
				claim(t, s, b.ID)
			}
			if l, e := s.Claim(ctx, a.ID, time.Minute); e != nil || l != nil {
				t.Fatal("replayed a turn", e)
			}
			if e = s.Renew(ctx, l, time.Minute); !errors.Is(e, domain.ErrStale) {
				t.Fatal("stale turn", e)
			}
			r, e := s.Load(ctx, a.ID)
			if e != nil || r.Active != "" || r.State != "reconcile" || r.Reason != "unknown_turn" || !r.Usage.Unknown || r.Usage.Turns != 1 || r.Epoch != l.Epoch {
				t.Fatal(r, e)
			}
			if changes, e := s.Recover(ctx, 5); e != nil || len(changes) != 0 {
				t.Fatal("replayed a recovery", changes, e)
			}
		})
	}
}

func TestExpiredWaitAndEffect(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	id := admit(t, s)
	for range 3 {
		ok(t, s, claim(t, s, id))
	}
	if l, e := s.Claim(ctx, id, time.Minute); e != nil || l != nil {
		t.Fatal(e)
	}
	r, e := s.Load(ctx, id)
	if e != nil || r.Wait == nil {
		t.Fatal(e)
	}
	if _, e = s.db.Exec("UPDATE runs SET snapshot=json_set(snapshot,'$.Wait.Expires',0)"); e != nil {
		t.Fatal(e)
	}
	if changes, e := s.Recover(ctx, 1); e != nil || len(changes) != 1 || changes[0].Reason != "wait_expired" {
		t.Fatal(changes, e)
	}
	if e = s.Decide(ctx, Decision{Run: id, Subject: r.Wait.Subject, Actor: "operator", Delivery: "late", Allow: true}); !errors.Is(e, domain.ErrStale) {
		t.Fatal(e)
	}
	i, w, p := seed(t)
	i.Native = "20"
	a, e := s.Admit(ctx, i, "abandoned", w, p)
	if e != nil {
		t.Fatal(e)
	}
	l := claim(t, s, a.ID)
	if _, e = s.BeginOperation(ctx, l, domain.Key("publish")); e != nil {
		t.Fatal(e)
	}
	if _, e = s.db.Exec("UPDATE slots SET expires=0; UPDATE runs SET snapshot=json_set(snapshot,'$.LeaseUntil',0) WHERE state='running'"); e != nil {
		t.Fatal(e)
	}
	if changes, e := s.Recover(ctx, 1); e != nil || len(changes) != 1 || changes[0].Reason != "unknown_effect" {
		t.Fatal(changes, e)
	}
	if e = s.Confirm(ctx, l, domain.Key("late")); !errors.Is(e, domain.ErrStale) {
		t.Fatal(e)
	}
	if again, e := s.Claim(ctx, a.ID, time.Minute); e != nil || again != nil {
		t.Fatal("unknown external write retried", e)
	}
}
