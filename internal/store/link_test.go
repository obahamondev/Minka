package store

import (
	"errors"
	"github.com/obahamondev/Minka/internal/domain"
	"testing"
	"time"
)

func TestLinkedChildren(t *testing.T) {
	ctx := t.Context()
	db := database(t)
	i, w, p := seed(t)
	w.Mode = "preview"
	i.Native = "parent"
	parent, e := db.Admit(ctx, i, "parent", w, p)
	if e != nil {
		t.Fatal(e)
	}
	left := i
	left.Native = "first"
	left.Title = "Define response"
	a, e := db.Admit(ctx, left, "left", w, p)
	if e != nil {
		t.Fatal(e)
	}
	right := i
	right.Native = "second"
	right.Title = "Add assertions"
	right.BlockedBy = []domain.Ref{left.Ref}
	b, e := db.Admit(ctx, right, "right", w, p)
	if e != nil {
		t.Fatal(e)
	}
	ok(t, db, claim(t, db, parent.ID))
	route := claim(t, db, parent.ID)
	if e = db.Complete(ctx, route, Outcome{Action: "split", Manifest: domain.Key("route"), Tokens: new(int64)}); e != nil {
		t.Fatal(e)
	}
	if l, e := db.Claim(ctx, parent.ID, time.Minute); e != nil || l != nil {
		t.Fatal(e)
	}
	r, e := db.Load(ctx, parent.ID)
	if e != nil || r.Wait == nil || r.Wait.Node != "split_gate" {
		t.Fatal(e)
	}
	if e = db.Decide(ctx, Decision{Run: r.ID, Subject: r.Wait.Subject, Actor: "human", Delivery: "approved", Allow: true}); e != nil {
		t.Fatal(e)
	}
	l := claim(t, db, parent.ID)
	out := Outcome{Action: "ok", Manifest: domain.Key("links"), Links: map[string]string{"left": a.ID, "right": a.ID}, Children: []Child{{ID: "left", Summary: left.Title}, {ID: "right", Summary: right.Title}}}
	if e = db.Complete(ctx, l, out); !errors.Is(e, domain.ErrDenied) {
		t.Fatal(e)
	}
	out.Links["right"] = b.ID
	if e = db.Complete(ctx, l, out); !errors.Is(e, domain.ErrConflict) {
		t.Fatal(e)
	}
	out.Children[1].Needs = []string{"left"}
	if e = db.Complete(ctx, l, out); e != nil {
		t.Fatal(e)
	}
	if next, e := db.Claim(ctx, parent.ID, time.Minute); e != nil || next != nil {
		t.Fatal(e)
	}
	r, e = db.Load(ctx, parent.ID)
	if e != nil || r.Wait == nil || r.Wait.Node != "children" || r.Active != "" {
		t.Fatal(e)
	}
	proof := map[string]string{a.ID: domain.Key("verify_staging"), b.ID: domain.Key("verify_staging")}
	if e = db.Aggregate(ctx, parent.ID, r.Wait.Subject, proof); !errors.Is(e, domain.ErrWait) {
		t.Fatal("unverified child", e)
	}
	if next, e := db.Claim(ctx, b.ID, time.Minute); e != nil || next != nil {
		t.Fatal("dependency ignored", e)
	}
	for _, id := range []string{a.ID, b.ID} {
		for _, node := range w.Nodes[:15] {
			lease, e := db.Claim(ctx, id, time.Minute)
			if e != nil {
				t.Fatal(e, node.ID)
			}
			if node.Kind == "wait" {
				child, e := db.Load(ctx, id)
				if e != nil || child.Wait == nil {
					t.Fatal(node.ID, e)
				}
				if e = db.Decide(ctx, Decision{Run: id, Subject: child.Wait.Subject, Actor: "test:reviewer", Delivery: child.Wait.Subject, Allow: true}); e != nil {
					t.Fatal(e)
				}
				continue
			}
			if lease == nil || lease.Node.ID != node.ID {
				t.Fatal("bad step", node.ID)
			}
			if node.Kind == "deploy" {
				if e = db.ReserveCost(ctx, *lease, new(int64)); e != nil {
					t.Fatal(e)
				}
				if _, e = db.BeginOperation(ctx, *lease, domain.Key("synthetic", id)); e != nil {
					t.Fatal(e)
				}
				if e = db.Confirm(ctx, *lease, domain.Key("receipt", id)); e != nil {
					t.Fatal(e)
				}
			}
			ok(t, db, *lease)
		}
	}
	if e = db.Aggregate(ctx, parent.ID, r.Wait.Subject, proof); e != nil {
		t.Fatal(e)
	}
	end, e := db.Load(ctx, parent.ID)
	if e != nil || end.State != "report_delivered" || end.Usage.Turns != 1 || end.Records["implement"].Epoch != 0 {
		t.Fatal(e)
	}
}
