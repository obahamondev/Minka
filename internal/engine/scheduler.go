package engine

import (
	"context"
	"errors"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/store"
	"time"
)

// Tick considers one bounded page and dispatches at most one node. A caller
// may wake it from a timer or an authenticated event. No agent waits in a loop.
func (c *Controller) Tick(ctx context.Context) (*store.Run, error) {
	ids, e := c.State.DispatchQueue(ctx, time.Now().Unix(), 100, c.Refresh == nil)
	if e != nil {
		return nil, e
	}
	for _, id := range ids {
		r, e := c.State.Load(ctx, id)
		if e != nil {
			return nil, e
		}
		if r.Workflow.Mode != "fixture" && c.Refresh == nil {
			continue
		}
		if c.Refresh != nil && r.Wait == nil {
			if e = c.Refresh(ctx, r); e != nil {
				if errors.Is(e, domain.ErrStale) {
					continue
				}
				return nil, e
			}
		}
		l, e := c.State.Claim(ctx, id, 3*time.Minute)
		if errors.Is(e, domain.ErrBusy) {
			return nil, e
		}
		if e != nil {
			return nil, e
		}
		if l == nil {
			continue
		}
		if e = c.perform(ctx, *l); e != nil {
			return nil, e
		}
		return c.State.Load(ctx, id)
	}
	return nil, nil
}

// A worker receives cancellation on revocation, takeover or an operator
// stop. Every publication also requires a fresh transactional fence.
func (c *Controller) watch(ctx context.Context, l store.Lease, cancel context.CancelFunc) {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r, e := c.State.Load(ctx, l.Run.ID)
			if e != nil || !r.Held(l.Node.ID, l.Epoch, time.Now().Unix()) {
				cancel()
				return
			}
		}
	}
}
