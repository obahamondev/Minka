package engine

import (
	"context"
	"errors"
	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/release"
	"github.com/obahamondev/Minka/internal/store"
	"github.com/obahamondev/Minka/internal/tracker"
	"slices"
	"time"
)

// DeliveryPolicy pins the operator-approved target and artifact policies.
// Both environments share the immutable release. Access is granted separately.
type DeliveryPolicy struct {
	Stage                               release.Profile
	Production                          *release.Profile
	Build, Binding, Scope, IssuerPolicy string
}

func (p DeliveryPolicy) Version() string { return domain.Key("delivery.v1", p) }
func (p DeliveryPolicy) matches(r *store.Run) bool {
	if r == nil || !domain.ID(p.Binding) || !domain.Digest(p.Scope) || !domain.Digest(p.IssuerPolicy) || p.Build != r.Profile.Build || p.Version() != r.Profile.Version || p.Stage.Project != r.Item.Project || p.Stage.Policy != r.Profile.Policy || p.Stage.Target != r.Profile.Target || p.Stage.Environment != "staging" || p.Stage.Production || p.Stage.Target == "fixture" || !slices.Equal(p.Stage.Required, []string{"final-checks"}) {
		return false
	}
	if r.Workflow.Mode == "preview" {
		return p.Production == nil
	}
	prod := p.Production
	return r.Workflow.Mode == "production" && prod != nil && prod.Environment == "production" && prod.Production && prod.Project == p.Stage.Project && prod.Target == p.Stage.Target && prod.Policy == p.Stage.Policy && prod.BuildProfile == p.Stage.BuildProfile && prod.Registry == p.Stage.Registry && prod.DestinationHash != p.Stage.DestinationHash && slices.Equal(prod.Required, p.Stage.Required)
}

// BuildResult comes from a protected builder. A receipt is never accepted on
// the strength of an event, user-supplied SHA, tag or hash alone.
type BuildResult struct {
	Run                      string
	Descriptor, SBOM, Bundle []byte
	Native                   *release.Artifact
}
type Delivery struct {
	State        store.State
	Objects      artifacts.Store
	Config       DeliveryPolicy
	Broker       *release.Broker
	ReadBuild    func(context.Context, string, string) (BuildResult, error)
	VerifyOCI    func(context.Context, release.Descriptor, []byte, string) error
	VerifyNative func(context.Context, release.Artifact, []byte, string) error
	// Authorize verifies an independent human or staging policy decision.
	// It must bind the operator identity, live lease and operation purpose.
	Authorize    func(context.Context, store.Lease, release.Binding, string) (release.Grant, error)
	VerifySchema SchemaVerifier
	KnownGood    func(context.Context, release.Plan) (release.Plan, release.Evidence, error)
	Next         Executor
}

func (d Delivery) Execute(ctx context.Context, s *Step) error {
	switch s.Node.ID {
	case "build", "staging", "verify_staging", "production", "verify_production", "rollback", "verify_rollback":
	default:
		if d.Next == nil {
			return domain.ErrDenied
		}
		return d.Next.Execute(ctx, s)
	}
	if !d.Config.matches(s.Run) || d.State == nil || d.Objects == nil {
		return domain.ErrDenied
	}
	if s.Node.ID == "build" {
		return d.build(ctx, s)
	}
	if d.Broker == nil {
		return domain.ErrDenied
	}
	plans, e := d.plans(ctx, s)
	if e != nil {
		if s.Node.ID == "rollback" || s.Node.ID == "verify_rollback" {
			s.Result.Action = "incident"
			s.Result.Reason = "manual_recovery"
			return nil
		}
		return e
	}
	if s.Node.Kind == "check" {
		if err := d.observe(ctx, s, plans); err != nil {
			if s.Node.ID != "verify_rollback" {
				return err
			}
			s.Result.Action = "incident"
			s.Result.Reason = "manual_recovery"
		}
		return nil
	}
	if s.Node.Kind != "deploy" {
		return domain.ErrDenied
	}
	e = d.dispatch(ctx, s, plans)
	if e != nil && s.Node.ID == "rollback" && !errors.Is(e, domain.ErrUnknown) {
		s.Result.Action = "incident"
		s.Result.Reason = "manual_recovery"
		return nil
	}
	return e
}
func (d Delivery) wait(s *Step, sha, environment string) {
	s.Result = store.Outcome{Action: "event", Reason: "source_signal", Watch: &store.Watch{Binding: d.Config.Binding, Scope: d.Config.Scope, Head: sha, Environment: environment}}
}

func (d Delivery) build(ctx context.Context, s *Step) error {
	var merge tracker.MergeProof
	var checks []release.Check
	head := string(s.Inputs["merge"]["release.sha"])
	if d.ReadBuild == nil || s.Node.Kind != "release-build" || !domain.SHA(head) || s.Inputs["merge"].Decode("merge-proof.json", &merge) != nil || merge.Final != head || !domain.SHA(merge.Head) || !domain.SHA(merge.Tree) || !domain.Digest(merge.Gate) || merge.Merged <= 0 || merge.Base != s.Run.Profile.Base || merge.Gate != s.Run.Records["ci_merge_gate"].Output || !domain.Digest(merge.Subject) || s.Inputs["post_merge_ci"].Decode("checks.json", &checks) != nil || len(checks) == 0 {
		return domain.ErrDenied
	}
	last := int64(0)
	var ids []string
	for _, v := range checks {
		if v.At < merge.Merged || v.At > time.Now().Unix() {
			return domain.ErrStale
		}
		ids = append(ids, v.ID)
		last = max(last, v.At)
	}
	if e := release.CheckSet(ids, head, checks); e != nil {
		return e
	}
	final := []release.Check{{ID: "final-checks", Source: head, Status: "passed", At: last, Proof: domain.Key(merge.Subject, checks)}}
	src, e := d.ReadBuild(ctx, head, d.Config.IssuerPolicy)
	if errors.Is(e, domain.ErrWait) {
		d.wait(s, head, "")
		return nil
	}
	if e != nil {
		return e
	}
	var a release.Artifact
	p := d.Config.Stage
	if src.Native == nil {
		if d.VerifyOCI == nil {
			return domain.ErrDenied
		}
		a, e = release.Import(ctx, src.Descriptor, src.Bundle, src.SBOM, src.Run, head, p.BuildProfile, p.Registry, final, func(ctx context.Context, desc release.Descriptor, body []byte) error {
			return d.VerifyOCI(ctx, desc, body, d.Config.IssuerPolicy)
		})
		if e != nil {
			return e
		}
	} else {
		a = *src.Native
		if d.VerifyNative == nil || a.Type == "oci" || a.BuildRun != src.Run || len(src.Bundle) == 0 || a.Provenance != domain.Hash(src.Bundle) || len(a.Checks) > 0 {
			return domain.ErrDenied
		}
		if e = d.VerifyNative(ctx, a, src.Bundle, d.Config.IssuerPolicy); e != nil {
			return e
		}
		a.Checks = final
	}
	if _, e = release.NewPlan(a, p, head); e != nil {
		return e
	}
	if d.Config.Production != nil {
		if _, e = release.NewPlan(a, *d.Config.Production, head); e != nil {
			return e
		}
	}
	// Store only references to the protected inventory and attestation. They
	// remain in the authority's archive, outside of downstream agent inputs.
	return s.Output.JSON("release.json", a)
}

type deliveryPlans struct {
	stage, target, current release.Plan
	staged, failed, good   release.Evidence
	binding                release.Binding
}

func (d Delivery) plans(ctx context.Context, s *Step) (deliveryPlans, error) {
	var p deliveryPlans
	var a release.Artifact
	if s.Inputs["build"].Decode("release.json", &a) != nil {
		return p, domain.ErrCorrupt
	}
	sha := string(s.Inputs["merge"]["release.sha"])
	stage, e := release.NewPlan(a, d.Config.Stage, sha)
	if e != nil {
		return p, e
	}
	p.stage, p.target = stage, stage
	if s.Node.ID != "staging" && s.Node.ID != "verify_staging" {
		if d.Config.Production == nil || !d.Broker.Production || s.Inputs["verify_staging"].Decode("observation.json", &p.staged) != nil || !p.staged.Valid(stage) {
			return p, domain.ErrDenied
		}
		p.target, e = release.NewPlan(a, *d.Config.Production, sha)
		if e != nil {
			return p, e
		}
		p.current = p.target
	}
	if s.Node.ID == "rollback" {
		if d.KnownGood == nil || s.Inputs["verify_production"].Decode("observation.json", &p.failed) != nil {
			return p, release.ErrIncident
		}
		p.target, p.good, e = d.KnownGood(ctx, p.current)
		if e != nil || release.ValidateRecovery(p.current, p.target, p.failed, p.good, time.Now()) != nil {
			return p, release.ErrIncident
		}
	}
	if s.Node.ID == "verify_rollback" {
		if s.Inputs["rollback"].Decode("restored.json", &p.target) != nil || p.target.Profile.Hash() != p.current.Profile.Hash() || p.target.Release == p.current.Release {
			return p, release.ErrIncident
		}
	}
	p.binding, e = d.Broker.Binding(p.target)
	return p, e
}
func (p deliveryPlans) subject(s *Step) string {
	switch s.Node.ID {
	case "staging":
		return s.Run.Records["build"].Output
	case "production":
		return domain.Key(p.staged)
	case "rollback":
		return domain.Key(p.failed, p.good)
	}
	return ""
}
func (p deliveryPlans) intent(s *Step) string {
	return domain.Key("delivery.intent.v1", s.Key(), p.binding.Key(), p.subject(s))
}
