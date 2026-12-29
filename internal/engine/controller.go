// Package engine advances pinned runs. No provider executes in a SQL transaction.
package engine

import (
	"context"
	"errors"
	"fmt"
	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/store"
	"time"
)

type Inputs map[string]artifacts.Bundle
type Step struct {
	store.Lease
	Inputs Inputs
	Output artifacts.Bundle
	Result store.Outcome
}
type Executor interface {
	Execute(context.Context, *Step) error
}
type Controller struct {
	State   store.State
	Objects artifacts.Store
	Worker  Executor
	Refresh func(context.Context, *store.Run) error
	Observe func(string, string)
}

func manifest(r *store.Run, id string) artifacts.Manifest {
	rec := r.Records[id]
	schema := id + ".v1"
	for _, node := range r.Workflow.Nodes {
		if node.ID == id && node.Emits != "" {
			schema = node.Emits
		}
	}
	return artifacts.Manifest{Node: id, Run: r.ID, Schema: schema, Input: rec.Input, Epoch: rec.Epoch}
}
func (c *Controller) Read(ctx context.Context, r *store.Run) (Inputs, error) {
	in := Inputs{}
	for id, rec := range r.Records {
		if rec.State != "succeeded" || rec.Epoch == 0 {
			continue
		}
		b, e := artifacts.Read(ctx, c.Objects, rec.Output, manifest(r, id))
		if e != nil {
			return nil, fmt.Errorf("%s: %w", id, domain.ErrCorrupt)
		}
		in[id] = b
	}
	return in, nil
}

// Advance performs a finite number of transitions. A wait returns to the
// caller without retaining a worker, scheduler lock or database connection.
func (c *Controller) Advance(ctx context.Context, id string, auto bool, until string) (*store.Run, error) {
	for range 128 {
		r, e := c.State.Load(ctx, id)
		if e != nil {
			return nil, e
		}
		if until != "" {
			exists := false
			for _, n := range r.Nodes() {
				if n.ID == until {
					exists = true
					break
				}
			}
			if !exists {
				return r, domain.ErrInvalid
			}
			if r.Records[until].State == "succeeded" {
				return r, nil
			}
		}
		if auto && r.Workflow.Mode != "fixture" {
			return r, domain.ErrDenied
		}
		if r.Terminal() {
			_, e = c.Read(ctx, r)
			return r, e
		}
		if r.State == "blocked" || r.State == "reconcile" {
			return r, nil
		}
		if r.Wait != nil && r.Wait.Expires > time.Now().Unix() && auto && (r.Wait.Node == "spec_gate" || r.Wait.Node == "ci_merge_gate" || r.Wait.Node == "split_gate") {
			if _, e = c.Read(ctx, r); e != nil {
				return r, e
			}
			e = c.State.Decide(ctx, store.Decision{Run: id, Subject: r.Wait.Subject, Actor: "fixture", Delivery: r.Wait.Subject, Allow: true})
			if e != nil {
				return r, e
			}
			continue
		}
		if r.Wait != nil && r.Wait.Node == "children" && r.Wait.Expires > time.Now().Unix() {
			verified := map[string]string{}
			for _, childID := range r.Children {
				child, e := c.State.Load(ctx, childID)
				if e != nil {
					return r, e
				}
				if r.ChildProof(child) == "" {
					return r, nil
				}
				if r.Workflow.Mode != "fixture" {
					if c.Refresh == nil {
						return r, domain.ErrDenied
					}
					if e = c.Refresh(ctx, child); e != nil {
						return r, e
					}
				}
				if _, e = c.Read(ctx, child); e != nil {
					return r, e
				}
				verified[childID] = r.ChildProof(child)
			}
			if r.Workflow.Mode != "fixture" {
				if e = c.Refresh(ctx, r); e != nil {
					return r, e
				}
			}
			if e = c.State.Aggregate(ctx, id, r.Wait.Subject, verified); e != nil {
				return r, e
			}
			continue
		}
		if r.Workflow.Mode != "fixture" && c.Refresh == nil {
			return r, domain.ErrDenied
		}
		if c.Refresh != nil && r.Wait == nil {
			if e = c.Refresh(ctx, r); e != nil {
				return r, e
			}
		}
		l, e := c.State.Claim(ctx, id, 3*time.Minute)
		if e != nil {
			return r, e
		}
		if l == nil {
			after, e := c.State.Load(ctx, id)
			if e == nil && after.Wait != nil && auto && after.Version != r.Version {
				continue
			}
			return after, e
		}
		if e = c.perform(ctx, *l); e != nil {
			return l.Run, e
		}
		if l.Node.ID == until {
			return c.State.Load(ctx, id)
		}
	}
	return nil, domain.ErrBudget
}
func (c *Controller) perform(ctx context.Context, l store.Lease) error {
	deadline := time.Unix(l.Run.LeaseUntil, 0)
	work, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	go c.watch(work, l, cancel)
	in, e := c.Read(work, l.Run)
	step := Step{Lease: l, Inputs: in, Output: artifacts.Bundle{}, Result: store.Outcome{Action: "ok"}}
	if e == nil && c.Worker == nil {
		e = domain.ErrDenied
	}
	if e == nil {
		e = c.Worker.Execute(work, &step)
	}
	if e == nil && len(step.Output) > 0 {
		step.Result.Manifest, e = artifacts.Save(work, c.Objects, manifest(l.Run, l.Node.ID), step.Output)
	}
	if e != nil {
		step.Result.Action = "blocked"
		step.Result.Reason = "validation"
		switch {
		case errors.Is(e, domain.ErrUnknown):
			step.Result.Action = "reconcile"
			step.Result.Reason = "unknown_effect"
		case errors.Is(e, domain.ErrCorrupt):
			step.Result.Reason = "corrupt_artifact"
		case errors.Is(e, domain.ErrBudget):
			step.Result.Reason = "budget"
		case errors.Is(e, domain.ErrDenied):
			step.Result.Reason = "policy"
		case errors.Is(e, domain.ErrWait):
			step.Result.Reason = "needs_input"
		case errors.Is(e, context.Canceled):
			step.Result.Reason = "interrupted"
		}
	}
	if err := c.State.Complete(ctx, l, step.Result); err != nil {
		return err
	}
	if c.Observe != nil {
		c.Observe(l.Node.ID, step.Result.Action)
	}
	return e
}
