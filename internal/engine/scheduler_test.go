package engine

import (
	"github.com/obahamondev/Minka/internal/domain"
	"testing"
	"time"
)

func TestTickSkipsParkedWork(t *testing.T) {
	c, id := setup(t, "green")
	ctx := t.Context()
	parked, e := c.Advance(ctx, id, false, "")
	if e != nil || parked.Wait == nil {
		t.Fatal(e)
	}
	item := parked.Item
	item.Native = "new"
	item.Updated = item.Updated.Add(time.Second)
	a, e := c.State.Admit(ctx, item, "new", parked.Workflow, parked.Profile)
	if e != nil {
		t.Fatal(e)
	}
	next, e := c.Tick(ctx)
	if e != nil || next == nil || next.ID != a.ID || next.Epoch != 1 {
		t.Fatal(e)
	}
	after, e := c.State.Load(ctx, id)
	if e != nil || after.Version != parked.Version || after.Usage.Turns != parked.Usage.Turns {
		t.Fatal(e)
	}
	if _, e = c.Advance(ctx, id, false, "bad-node"); e != domain.ErrInvalid {
		t.Fatal(e)
	}
}
