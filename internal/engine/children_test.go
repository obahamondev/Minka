package engine

import (
	"github.com/obahamondev/Minka/internal/store"
	"testing"
)

func TestSplitDependencies(t *testing.T) {
	c, id := setup(t, "split")
	ctx := t.Context()
	r, e := c.Advance(ctx, id, true, "")
	if e != nil || len(r.Children) != 2 {
		t.Fatal(e)
	}
	if e = c.State.Decide(ctx, store.Decision{Run: id, Subject: r.Wait.Subject, Actor: "fixture", Delivery: "skip", Allow: true}); e == nil {
		t.Fatal("approval replaced child evidence")
	}
	verify := r.Children["verify"]
	child, e := c.Advance(ctx, verify, true, "")
	if e != nil || child.State != "waiting" || child.Usage.Turns != 0 {
		t.Fatal(e)
	}
	for _, k := range []string{"handler", "verify"} {
		ch, e := c.Advance(ctx, r.Children[k], true, "")
		if e != nil {
			t.Fatal(e)
		}
		if ch.State != "fixture_verified" {
			t.Fatalf("%s ended in %s (%s)", k, ch.State, ch.Reason)
		}
	}
	parent, e := c.Advance(ctx, id, true, "")
	if e != nil || parent.State != "report_delivered" || parent.Records["implement"].Epoch != 0 {
		t.Fatal(e)
	}
}
