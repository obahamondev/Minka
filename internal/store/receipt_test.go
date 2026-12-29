package store

import (
	"errors"
	"github.com/obahamondev/Minka/internal/domain"
	"testing"
	"time"
)

func TestAtomicCompletionReceipt(t *testing.T) {
	ctx := t.Context()
	db := database(t)
	i, w, p := seed(t)
	i.Native = "receipt-test"
	w.Mode = "production"
	w.Defaults.Production.Enabled = true
	w.Nodes[16].Enabled = nil
	w.Nodes[17].Enabled = nil
	a, e := db.Admit(ctx, i, "source", w, p)
	if e != nil {
		t.Fatal(e)
	}
	var op string
	for _, node := range w.Nodes {
		l, e := db.Claim(ctx, a.ID, time.Minute)
		if e != nil {
			t.Fatal(node.ID, e)
		}
		if node.Kind == "wait" {
			r, e := db.Load(ctx, a.ID)
			if e != nil || r.Wait == nil || r.Wait.Node != node.ID {
				t.Fatal(node.ID, e)
			}
			if e = db.Decide(ctx, Decision{Run: a.ID, Actor: "test:operator", Delivery: node.ID, Subject: r.Wait.Subject, Allow: true}); e != nil {
				t.Fatal(e)
			}
			continue
		}
		if l == nil || l.Node.ID != node.ID {
			t.Fatal(node.ID)
		}
		if node.Kind == "deploy" {
			if e = db.Complete(ctx, *l, Outcome{Action: "ok", Manifest: domain.Key("no-receipt")}); !errors.Is(e, domain.ErrDenied) {
				t.Fatal("no journal proof", e)
			}
			if e = db.ReserveCost(ctx, *l, new(int64)); e != nil {
				t.Fatal(e)
			}
			if _, e = db.BeginOperation(ctx, *l, domain.Key("test", node.ID)); e != nil {
				t.Fatal(e)
			}
			if e = db.Confirm(ctx, *l, domain.Key("ack", node.ID)); e != nil {
				t.Fatal(e)
			}
			op = l.Key()
		}
		ok(t, db, *l)
	}
	var n Notice
	for range 4 {
		n, e = db.Take(ctx, TrackerTarget(i.Binding))
		if e != nil {
			t.Fatal(e)
		}
		if n.Event.State == "prod_verified" {
			break
		}
		if current, e := db.NoticeCurrent(ctx, n); e != nil || current {
			t.Fatal(e, "an obsolete wait is current")
		}
		if e = db.Acknowledge(ctx, n.Key, domain.Key("obsolete", n.Key)); e != nil {
			t.Fatal(e)
		}
	}
	if n.Event.State != "prod_verified" {
		t.Fatal(n)
	}
	if e = db.SettleCost(ctx, op, 0, domain.Key("test:meter")); e != nil {
		t.Fatal(e)
	}
	if current, e := db.NoticeCurrent(ctx, n); e != nil || !current {
		t.Fatal(e, "accounting superseded a valid receipt")
	}
	if _, e = db.db.Exec("CREATE TRIGGER fail BEFORE INSERT ON outbox BEGIN SELECT RAISE(ABORT,'test'); END"); e != nil {
		t.Fatal(e)
	}
	if e = db.ConfirmNotice(ctx, n, "readback"); e == nil {
		t.Fatal("partial receipt accepted")
	}
	if _, e = db.PendingNotice(ctx, n.Target, n.Key); e != nil {
		t.Fatal("lost original notice", e)
	}
	if _, e = db.db.Exec("DROP TRIGGER fail"); e != nil {
		t.Fatal(e)
	}
	for range 2 {
		if e = db.ConfirmNotice(ctx, n, "readback"); e != nil {
			t.Fatal(e)
		}
	}
	end, e := db.Load(ctx, a.ID)
	if e != nil || end.State != "done" || end.Version != n.Event.Version+2 {
		t.Fatal(e, end.State, end.Version)
	}
	if e = db.CloseProduction(ctx, a.ID, domain.Key("wrong")); !errors.Is(e, domain.ErrStale) {
		t.Fatal(e)
	}
}
