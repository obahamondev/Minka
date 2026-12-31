package engine

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/obahamondev/Minka/internal/agent"
	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/store"
	"github.com/obahamondev/Minka/internal/tracker"
	"github.com/obahamondev/Minka/internal/workflow"
)

type Source interface {
	tracker.Adapter
	Source() (tracker.Binding, error)
}

// Services belongs to the trusted installation. The project configuration
// cannot select a program or supply a credential. Approval, execution and
// delivery have separate authorities, each scoped to its own operation.
type Services struct {
	State          *store.DB
	Objects        artifacts.Store
	Tickets        Source
	Repository     tracker.Client
	Runtime        agent.Adapter
	PermitTurn     func(context.Context, store.Lease) error
	VerifyDecision func(context.Context, store.Decision, store.Wait) error
	Materialize    func(context.Context, agent.Scope, []byte, *Step) error
	Check          QualityRunner
	Children       ResolveChildren
	Delivery       Delivery
}

type Factory struct {
	policy          AgentPolicy
	controller      Controller
	intake, signals tracker.Intake
	scope, graph    string
	verify          func(context.Context, store.Decision, store.Wait) error
	delivery        Delivery
}

// Bind freezes the graph and both source identities for one installation.
// Recovery uses exactly the same chain of executors as initial admission.
func (p Project) Bind(w workflow.Workflow, ops Services) (*Factory, error) {
	if ops.State == nil || ops.Objects == nil || ops.Tickets == nil || ops.Runtime == nil || ops.PermitTurn == nil || ops.VerifyDecision == nil || ops.Materialize == nil || ops.Check == nil {
		return nil, domain.ErrDenied
	}
	// Detach slices and pointers from the caller's mutable configuration.
	type settings struct {
		Project Project
		Flow    workflow.Workflow
	}
	raw, e := json.Marshal(settings{p, w})
	var frozen settings
	if e != nil || domain.Strict(raw, &frozen) != nil {
		return nil, domain.ErrInvalid
	}
	p, w = frozen.Project, frozen.Flow
	b, e := p.compile(w)
	if e != nil {
		return nil, e
	}
	caps := ops.Runtime.Capabilities()
	if !caps.Supports(w.Provider, w.Defaults.Budget) || caps.Protocol != p.Protocol || ops.Runtime.Name() != w.Provider {
		return nil, domain.ErrDenied
	}
	from, e := ops.Tickets.Source()
	if e != nil || domain.Key(from) != domain.Key(p.Source) {
		return nil, domain.ErrDenied
	}
	repo, e := ops.Repository.Source()
	if e != nil || domain.Key(repo) != domain.Key(p.Repository) {
		return nil, domain.ErrDenied
	}
	ops.Repository.Binding = p.Repository
	intake := tracker.Intake{Adapter: ops.Tickets, State: ops.State, Profile: b.profile, Workflow: w}
	f := &Factory{policy: b.policy, intake: intake, signals: intake, scope: domain.Key(from), graph: w.Hash(), verify: ops.VerifyDecision}
	f.signals.Adapter = ops.Repository
	core := executorFunc(func(ctx context.Context, s *Step) error {
		switch s.Node.ID {
		case "intake":
			if s.Run.Item.Binding != p.Source.ID || s.Run.Item.Disposition() != "ready" {
				return domain.ErrDenied
			}
			return s.Output.JSON("work-item.json", s.Run.Item)
		case "split":
			return linkSplit(ctx, s, ops.Children)
		default:
			return domain.ErrDenied
		}
	})
	d := ops.Delivery
	d.State, d.Objects, d.Config, d.Next = ops.State, ops.Objects, b.config, core
	f.delivery = d
	gh := GitHubChecks{Grants: ops.State, Client: ops.Repository, Policy: p.Review, Next: d}
	qa := Quality{RunnerDigest: p.Checker, Run: ops.Check, Next: gh}
	roles := &AgentExecutor{DB: ops.State, Objects: ops.Objects, Runtime: ops.Runtime, Policy: b.policy, Deterministic: qa, Materialize: ops.Materialize}
	scoped := func(r *store.Run) bool {
		src, e := ops.Tickets.Source()
		return e == nil && domain.Key(src) == f.scope && r.Profile == b.profile && r.Workflow.Hash() == f.graph && r.Item.Binding == p.Source.ID
	}
	f.controller = Controller{State: ops.State, Objects: ops.Objects,
		Refresh: func(ctx context.Context, r *store.Run) error {
			if !scoped(r) {
				return domain.ErrStale
			}
			return intake.Refresh(ctx, r)
		},
		Worker: executorFunc(func(ctx context.Context, s *Step) error {
			if !scoped(s.Run) {
				return domain.ErrStale
			}
			if s.Node.Kind == "agent" {
				if ops.Runtime.Capabilities() != caps {
					return domain.ErrDenied
				}
				if s.Node.ID == "implement" {
					if e := b.policy.CheckSpec(s.Run, s.Inputs["spec"], true); e != nil {
						return e
					}
				}
				if e := ops.PermitTurn(ctx, s.Lease); e != nil {
					return e
				}
				if e := ops.State.ValidateLease(ctx, s.Lease); e != nil {
					return e
				}
			}
			return roles.Execute(ctx, s)
		})}
	return f, nil
}

type executorFunc func(context.Context, *Step) error

func (f executorFunc) Execute(ctx context.Context, s *Step) error { return f(ctx, s) }

func (f *Factory) Poll(ctx context.Context) (string, int, error) {
	return f.intake.PollBound(ctx, "", f.scope)
}

// Events may change readiness, never start work on the HTTP goroutine.
func (f *Factory) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	src, e := f.intake.Adapter.(Source).Source()
	if e != nil || domain.Key(src) != f.scope {
		http.Error(w, "binding unavailable", http.StatusForbidden)
		return
	}
	if kind := r.Header.Get("X-GitHub-Event"); kind != "" && kind != "issues" {
		f.signals.ServeHTTP(w, r)
		return
	}
	f.intake.ServeHTTP(w, r)
}
func (f *Factory) load(ctx context.Context, id string) (*store.Run, error) {
	r, e := f.intake.State.Load(ctx, id)
	if e != nil {
		return nil, e
	}
	if r.Profile != f.intake.Profile || r.Workflow.Hash() != f.graph {
		return nil, domain.ErrStale
	}
	return r, nil
}
func (f *Factory) Advance(ctx context.Context, id, until string) (*store.Run, error) {
	if _, e := f.load(ctx, id); e != nil {
		return nil, e
	}
	return f.controller.Advance(ctx, id, false, until)
}
func (f *Factory) Decide(ctx context.Context, d store.Decision) error {
	r, e := f.load(ctx, d.Run)
	if e != nil {
		return e
	}
	if r.Wait == nil || r.Wait.Kind != r.Wait.Node || r.Wait.Subject != d.Subject || r.Wait.Expires <= time.Now().Unix() || d.Actor == "fixture" {
		return domain.ErrStale
	}
	if e = f.controller.Refresh(ctx, r); e != nil {
		return e
	}
	in, e := f.controller.Read(ctx, r)
	if e != nil {
		return e
	}
	if d.Allow && r.Wait.Node == "spec_gate" {
		if e = f.policy.CheckSpec(r, in["spec"], false); e != nil {
			return e
		}
	}
	if e = f.verify(ctx, d, *r.Wait); e != nil {
		return e
	}
	return f.intake.State.Decide(ctx, d)
}
func (f *Factory) Reconcile(ctx context.Context, id string) error {
	if _, e := f.load(ctx, id); e != nil {
		return e
	}
	return f.delivery.Reconcile(ctx, id)
}
