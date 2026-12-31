package engine

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/release"
	"github.com/obahamondev/Minka/internal/store"
	"time"
)

func (p deliveryPlans) validReceipt(r release.Receipt) bool {
	return r.Match(p.target) && r.ID == p.binding.Key() && r.Revision == p.binding.Revision && r.At <= time.Now().Unix()
}

func (p deliveryPlans) grant(s *Step, g release.Grant, at time.Time) error {
	plan := p.target
	if !domain.ID(g.Actor) || g.Actor == "fixture" || g.Release != plan.Release || g.Digest != plan.Artifact.Digest || g.Profile != plan.Profile.Hash() || g.Policy != plan.Profile.Policy || g.Environment != plan.Profile.Environment || g.Evidence != p.subject(s) || !domain.Digest(g.Evidence) || g.Expires <= at.Unix() || g.Expires > at.Unix()+900 {
		return domain.ErrDenied
	}
	switch s.Node.ID {
	case "production":
		return release.Authorize(p.stage, p.target, p.staged, g, at)
	case "rollback":
		return release.ValidateRecovery(p.current, p.target, p.failed, p.good, at)
	case "staging":
		return nil
	}
	return domain.ErrDenied
}

func (d Delivery) save(ctx context.Context, p deliveryPlans, r release.Receipt) (string, error) {
	if !p.validReceipt(r) {
		return "", domain.ErrStale
	}
	b, e := json.Marshal(r)
	if e != nil {
		return "", e
	}
	key, e := d.Objects.Put(ctx, b)
	if e != nil {
		return "", e
	}
	if key != domain.Hash(b) {
		return "", domain.ErrCorrupt
	}
	return key, nil
}

// A second lease can consume a confirmed receipt. A lost reply is never
// replayed as another traffic switch, even when cancellation wins the race.
func (d Delivery) dispatch(ctx context.Context, s *Step, p deliveryPlans) error {
	if d.Broker.Permit == nil || d.Broker.Monitor == nil || d.Broker.Driver == nil || d.Authorize == nil {
		return domain.ErrDenied
	}
	schema, e := d.reviewSchema(ctx, s, p)
	if e != nil {
		return e
	}
	g, e := d.Authorize(ctx, s.Lease, p.binding, p.subject(s))
	if e != nil {
		return e
	}
	if e = p.grant(s, g, time.Now()); e != nil {
		return e
	}
	if e = d.State.ReserveCost(ctx, s.Lease, p.target.Profile.CostMicros); e != nil {
		return e
	}
	intent := p.intent(s)
	prior, e := d.State.BeginOperation(ctx, s.Lease, intent)
	if e != nil {
		return e
	}
	var r release.Receipt
	if prior != "" {
		b, e := d.Objects.Get(ctx, prior)
		if e != nil || domain.Hash(b) != prior || domain.Strict(b, &r) != nil || !p.validReceipt(r) {
			return domain.ErrCorrupt
		}
	} else {
		broker := *d.Broker
		permit := broker.Permit
		broker.Permit = func(ctx context.Context, action string, v release.Binding, key string) error {
			purpose := map[string]string{"staging": "deploy", "production": "promote", "rollback": "rollback"}[s.Node.ID]
			if purpose != action || v.Key() != p.binding.Key() || key != s.Key() || !v.Valid() {
				return domain.ErrDenied
			}
			if err := permit(ctx, action, v, key); err != nil {
				return err
			}
			if err := p.grant(s, g, time.Now()); err != nil {
				return err
			}
			if schema != nil {
				current, e := d.reviewSchema(ctx, s, p)
				if e != nil {
					return e
				}
				if current == nil || *current != *schema {
					return domain.ErrStale
				}
			}
			return d.State.CheckOperation(ctx, s.Lease, intent)
		}
		switch s.Node.ID {
		case "staging":
			r, e = broker.Deploy(ctx, p.target, s.Key())
		case "production":
			r, e = broker.Promote(ctx, p.stage, p.target, p.staged, g, s.Key())
		case "rollback":
			r, e = broker.Rollback(ctx, p.failed.Receipt, p.good.Receipt, s.Key())
		default:
			return domain.ErrDenied
		}
		if e != nil {
			return domain.ErrUnknown
		}
		digest, err := d.save(ctx, p, r)
		if err != nil || d.State.Confirm(ctx, s.Lease, digest) != nil {
			return domain.ErrUnknown
		}
	}
	if s.Node.ID == "rollback" {
		if e = s.Output.JSON("restored.json", p.target); e != nil {
			return e
		}
	}
	if schema != nil {
		if e = s.Output.JSON("schema-review.json", schema); e != nil {
			return e
		}
	}
	return s.Output.JSON("receipt.json", r)
}

func (d Delivery) observe(ctx context.Context, s *Step, p deliveryPlans) error {
	source := map[string]string{"verify_staging": "staging", "verify_production": "production", "verify_rollback": "rollback"}[s.Node.ID]
	var r release.Receipt
	if s.Inputs[source].Decode("receipt.json", &r) != nil || !p.validReceipt(r) {
		return domain.ErrCorrupt
	}
	evidence, e := d.Broker.Verify(ctx, r)
	if errors.Is(e, domain.ErrWait) || errors.Is(e, domain.ErrUnknown) {
		d.wait(s, r.Source, r.Environment)
		return nil
	}
	if e != nil {
		return e
	}
	if evidence.Receipt != r {
		return domain.ErrStale
	}
	if e = s.Output.JSON("observation.json", evidence); e != nil {
		return e
	}
	if evidence.Valid(p.target) {
		return nil
	}
	s.Result.Reason = "failed_health"
	switch source {
	case "staging":
		s.Result.Action = "blocked"
	case "production":
		s.Result.Action = "incident"
		if p.target.Profile.PermitRollback && p.target.Profile.SchemaCompatible && d.KnownGood != nil {
			s.Result.Action = "rollback"
		}
	case "rollback":
		s.Result.Action = "incident"
	}
	return nil
}

// Reconcile uses only provider reads, including for a canceled run. It binds
// inspection to the same plan, destination, operation key and evidence.
func (d Delivery) Reconcile(ctx context.Context, id string) error {
	if d.State == nil || d.Objects == nil || d.Broker == nil {
		return domain.ErrDenied
	}
	pending, e := d.State.Pending(ctx, id)
	if e != nil {
		return e
	}
	r, e := d.State.Load(ctx, id)
	if e != nil {
		return e
	}
	if !d.Config.matches(r) || r.State != "reconcile" && !r.Terminal() {
		return domain.ErrDenied
	}
	n, e := r.Next()
	if e != nil || n.Kind != "deploy" || n.ID != pending.Node {
		return domain.ErrStale
	}
	c := Controller{State: d.State, Objects: d.Objects}
	in, e := c.Read(ctx, r)
	if e != nil {
		return e
	}
	s := &Step{Lease: store.Lease{Run: r, Node: n, Input: r.Input(n), Epoch: r.Epoch}, Inputs: in}
	p, e := d.plans(ctx, s)
	if e != nil {
		return e
	}
	if pending.Run != id || pending.Key != s.Key() || pending.Intent != p.intent(s) {
		return domain.ErrStale
	}
	receipt, e := d.Broker.Inspect(ctx, p.binding.Key())
	if e != nil {
		return e
	}
	digest, e := d.save(ctx, p, receipt)
	if e != nil {
		return e
	}
	return d.State.Resolve(ctx, pending, digest)
}
