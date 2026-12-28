package tracker

import (
	"context"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/store"
)

// SyncOne is an explicit, scoped broker action. The read-only intake CLI
// does not invoke it. A missing receipt leaves the entry for inspection.
func (s Intake) SyncOne(ctx context.Context, binding string) error {
	n, e := s.State.Take(ctx, store.TrackerTarget(binding))
	if e != nil {
		return e
	}
	r, e := s.State.Load(ctx, n.Run)
	if e != nil {
		return e
	}
	if r.Item.Binding != binding || r.Item.Project != s.Profile.Project || r.Workflow.Mode == "fixture" || r.Workflow.Mode == "pilot" || r.Profile.Target == "inbox" {
		return Denied
	}
	if r.State != n.Event.State || r.Version != n.Event.Version {
		return s.State.Acknowledge(ctx, n.Key, domain.Key("obsolete", n.Key))
	}
	ref, e := s.Adapter.Update(ctx, r.Item, Patch{State: r.State, Run: n.Run}, n.Key)
	if e != nil {
		return e
	}
	if !domain.ID(ref) {
		return domain.ErrUnknown
	}
	if e = s.State.Acknowledge(ctx, n.Key, domain.Key(binding, n.Key, ref)); e != nil {
		return e
	}
	if r.State == "prod_verified" {
		return s.State.CloseProduction(ctx, n.Run, n.Key)
	}
	return nil
}
