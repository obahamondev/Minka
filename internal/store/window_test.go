package store

import (
	"errors"
	"github.com/obahamondev/Minka/internal/domain"
	"testing"
	"time"
)

func TestHumanMergeWait(t *testing.T) {
	ctx := t.Context()
	db := database(t)
	item, w, p := seed(t)
	w.Mode = "preview"
	a, e := db.Admit(ctx, item, "initial", w, p)
	if e != nil {
		t.Fatal(e)
	}
	for range 12 {
		lease, e := db.Claim(ctx, a.ID, time.Minute)
		if e != nil {
			t.Fatal(e)
		}
		if lease == nil {
			r, e := db.Load(ctx, a.ID)
			if e != nil || r.Wait == nil {
				t.Fatal(e)
			}
			if e = db.Decide(ctx, Decision{Run: r.ID, Subject: r.Wait.Subject, Actor: "reviewer", Delivery: r.Wait.Subject, Allow: true}); e != nil {
				t.Fatal(e)
			}
			continue
		}
		if lease.Node.ID != "merge" {
			ok(t, db, *lease)
			continue
		}
		window, e := db.MergeWindow(ctx, *lease)
		if e != nil || window.Subject == "" || window.Expires <= window.Issued {
			t.Fatal(e)
		}
		watch := Watch{Binding: item.Binding, Scope: p.Policy, Head: p.Base, Pull: 7}
		if e = db.Complete(ctx, *lease, Outcome{Action: "event", Reason: "source_signal", Watch: &watch}); e != nil {
			t.Fatal(e)
		}
		if _, e = db.MergeWindow(ctx, *lease); !errors.Is(e, domain.ErrStale) {
			t.Fatal("expired lease reused", e)
		}
		v := Signal{Watch: watch, Kind: "review", Delivery: "merged", Digest: domain.Key("notification")}
		if count, e := db.Notify(ctx, v); e != nil || count != 1 {
			t.Fatal(count, e)
		}
		fresh := claim(t, db, a.ID)
		if fresh.Node.ID != "merge" || fresh.Run.Usage.Turns != lease.Run.Usage.Turns {
			t.Fatal("consumed extra model turn")
		}
		if again, e := db.MergeWindow(ctx, fresh); e != nil || window != again {
			t.Fatal("grant replaced", e)
		}
		return
	}
	t.Fatal("merge gate not reached")
}
