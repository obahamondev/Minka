// Package release contains pure checks shared by fixtures and hosted brokers.
// An agent cannot create a grant or replace provider evidence with text.
package release

import (
	"context"
	"errors"
	"github.com/obahamondev/Minka/internal/domain"
	"slices"
	"strings"
	"time"
)

type Check struct {
	ID, Source, Status, Proof string
	At                        int64
}

func CheckSet(required []string, sha string, checks []Check) error {
	if !domain.SHA(sha) || len(required) == 0 {
		return domain.ErrInvalid
	}
	seen := map[string]bool{}
	for _, c := range checks {
		if !domain.ID(c.ID) || seen[c.ID] || c.Source != sha || c.Status != "passed" || !domain.Digest(c.Proof) || c.At <= 0 {
			return domain.ErrDenied
		}
		seen[c.ID] = true
	}
	expected := map[string]bool{}
	for _, k := range required {
		if expected[k] {
			return domain.ErrInvalid
		}
		expected[k] = true
		if !seen[k] {
			return domain.ErrDenied
		}
	}
	return nil
}

type Artifact struct {
	Type, Source, BuildRun, Digest, RegistryRef, BuildProfile, Provenance, SBOM, Scan string
	Checks                                                                            []Check
}

func (a Artifact) Validate(final, profile string, required []string) error {
	if !slices.Contains([]string{"binary", "oci", "lambda_zip", "vercel_prebuilt"}, a.Type) || a.Source != final || !domain.ID(a.BuildRun) || !domain.Digest(a.Digest) || !domain.Digest(profile) || a.BuildProfile != profile || !domain.Digest(a.Provenance) || a.RegistryRef == "" || strings.Contains(a.RegistryRef, ":latest") || !strings.HasSuffix(a.RegistryRef, a.Digest) {
		return domain.ErrDenied
	}
	if a.Type == "oci" && (!domain.Digest(a.SBOM) || a.Scan != "passed" || !strings.HasSuffix(a.RegistryRef, "@"+a.Digest)) {
		return domain.ErrDenied
	}
	if a.Scan != "passed" && a.Scan != "not_applicable" {
		return domain.ErrDenied
	}
	return CheckSet(required, final, a.Checks)
}

type Profile struct {
	DestinationHash                                                       string
	Project, Version, Target, Environment, Policy, BuildProfile, Registry string
	Production, PermitRollback, SchemaCompatible                          bool
	CostMicros, CapMicros                                                 *int64
	ObservationSeconds, EvidenceAgeSeconds                                int64
	Required                                                              []string
}

func (p Profile) Hash() string { return domain.Key(p) }

type Plan struct {
	Artifact Artifact
	Profile  Profile
	Release  string
}

// Validate checks the target policy before a builder or agent is contacted.
func (p Profile) Validate() error {
	if !domain.Digest(p.BuildProfile) || p.Registry == "" || len(p.Required) == 0 || !slices.Contains([]string{"fixture", "ecs-fargate", "lambda", "vercel"}, p.Target) || p.Production != (p.Environment == "production") {
		return domain.ErrDenied
	}
	seen := map[string]bool{}
	for _, id := range p.Required {
		if !domain.ID(id) || seen[id] {
			return domain.ErrInvalid
		}
		seen[id] = true
	}
	if !domain.ID(p.Project) || !domain.ID(p.Version) || !domain.Digest(p.Policy) || !slices.Contains([]string{"staging", "production"}, p.Environment) || p.Environment == "production" && !p.Production {
		return domain.ErrDenied
	}
	if p.Target != "fixture" {
		if p.CostMicros == nil || p.CapMicros == nil || *p.CostMicros < 0 || *p.CapMicros < 0 || *p.CostMicros > *p.CapMicros {
			return domain.ErrBudget
		}
		if !domain.Digest(p.DestinationHash) || p.ObservationSeconds <= 0 || p.ObservationSeconds > 3600 || p.EvidenceAgeSeconds <= 0 || p.EvidenceAgeSeconds > 3600 {
			return domain.ErrDenied
		}
	} else if p.Environment != "staging" || p.Production || p.CostMicros != nil && *p.CostMicros != 0 || p.CapMicros != nil && *p.CapMicros != 0 {
		return domain.ErrDenied
	}

	return nil
}
func NewPlan(a Artifact, p Profile, final string) (Plan, error) {
	if e := p.Validate(); e != nil {
		return Plan{}, e
	}
	family := map[string][]string{"fixture": {"binary"}, "ecs-fargate": {"oci"}, "lambda": {"lambda_zip", "oci"}, "vercel": {"vercel_prebuilt"}}
	if !slices.Contains(family[p.Target], a.Type) || p.Registry == "" || a.RegistryRef != p.Registry+"@"+a.Digest {
		return Plan{}, domain.ErrDenied
	}
	if e := a.Validate(final, p.BuildProfile, p.Required); e != nil {
		return Plan{}, e
	}
	return Plan{a, p, domain.Key(p.Project, final, a.BuildProfile, a.Digest)}, nil
}

type Receipt struct {
	ID, Release, Environment, Source, Digest, Profile, Revision string
	At                                                          int64
}

func (r Receipt) Match(p Plan) bool {
	return domain.ID(r.ID) && domain.ID(r.Revision) && r.Release == p.Release && r.Environment == p.Profile.Environment && r.Source == p.Artifact.Source && r.Digest == p.Artifact.Digest && r.Profile == p.Profile.Hash() && r.At > 0
}

// Observation comes from the trusted monitor for a specific deployment.
// Application code cannot certify its own monitoring window.
type Observation struct {
	Subject, Proof string
	Start, End     int64
	Healthy        bool
}

func (o Observation) covers(r Receipt, p Profile, now int64) bool {
	return o.Subject == domain.Key(r) && domain.Digest(o.Proof) && o.Start >= r.At && o.End >= o.Start && o.End-o.Start >= p.ObservationSeconds && o.End <= now && now-o.End <= p.EvidenceAgeSeconds
}

type Evidence struct {
	Receipt                Receipt
	LiveSource, LiveDigest string
	Ready, Healthy, Smoke  bool
	Observed               int64
	Monitor                *Observation
}

func (v Evidence) Valid(p Plan) bool {
	if !v.Receipt.Match(p) || v.LiveSource != p.Artifact.Source || v.LiveDigest != p.Artifact.Digest || !v.Ready || !v.Healthy || !v.Smoke || v.Observed < v.Receipt.At {
		return false
	}
	for _, c := range p.Artifact.Checks {
		if c.At > v.Receipt.At {
			return false
		}
	}
	return p.Profile.Target == "fixture" || v.Monitor != nil && v.Monitor.Healthy && v.Monitor.covers(v.Receipt, p.Profile, v.Observed)
}

type Grant struct {
	Actor, Release, Digest, Profile, Environment, Policy, Evidence string
	Expires                                                        int64
}

func Authorize(stage, prod Plan, v Evidence, g Grant, now time.Time) error {
	expected, e := NewPlan(prod.Artifact, prod.Profile, prod.Artifact.Source)
	if e != nil || expected.Release != prod.Release {
		return domain.ErrDenied
	}
	validStage, e := NewPlan(stage.Artifact, stage.Profile, stage.Artifact.Source)
	if e != nil || validStage.Release != stage.Release || stage.Profile.Environment != "staging" || prod.Profile.Environment != "production" || !prod.Profile.Production || !v.Valid(stage) || stage.Profile.Target != prod.Profile.Target || stage.Profile.DestinationHash == prod.Profile.DestinationHash || stage.Release != prod.Release || stage.Profile.Policy != prod.Profile.Policy || domain.Key(stage.Artifact) != domain.Key(prod.Artifact) {
		return domain.ErrDenied
	}
	if !domain.ID(g.Actor) || g.Expires <= now.Unix() || g.Release != prod.Release || g.Digest != prod.Artifact.Digest || g.Profile != prod.Profile.Hash() || g.Environment != "production" || g.Policy != prod.Profile.Policy || g.Evidence != domain.Key(v) || v.Observed > now.Unix() || now.Unix()-v.Observed > stage.Profile.EvidenceAgeSeconds || g.Expires-now.Unix() > 900 {
		return domain.ErrStale
	}
	return nil
}

type Registry interface {
	Publish(context.Context, Artifact, string) (string, error)
	Lookup(context.Context, string) (Artifact, error)
}
type Deployer interface {
	Deploy(context.Context, Plan, string) (Receipt, error)
	Inspect(context.Context, string) (Receipt, error)
	Verify(context.Context, Receipt) (Evidence, error)
	Promote(context.Context, Plan, Plan, Evidence, Grant, string) (Receipt, error)
	Rollback(context.Context, Receipt, Receipt, string) (Receipt, error)
}

var ErrIncident = errors.New("incident: manual intervention required")

// ValidateRecovery only evaluates the known-good and failed evidence. A
// durable executor can park between restoring the target and rechecking it.
func ValidateRecovery(current, prior Plan, failed, good Evidence, at time.Time) error {
	p := current.Profile
	if currentPlan, err := NewPlan(current.Artifact, p, current.Artifact.Source); err != nil || currentPlan.Release != current.Release {
		return ErrIncident
	}
	if priorPlan, err := NewPlan(prior.Artifact, prior.Profile, prior.Artifact.Source); err != nil || priorPlan.Release != prior.Release {
		return ErrIncident
	}
	now := at.Unix()
	if failed.Observed < failed.Receipt.At || failed.Observed > now || now-failed.Observed > p.EvidenceAgeSeconds || failed.LiveSource != current.Artifact.Source || failed.LiveDigest != current.Artifact.Digest {
		return ErrIncident
	}
	if failed.Ready && failed.Healthy && failed.Smoke && (failed.Monitor == nil || failed.Monitor.Healthy || !failed.Monitor.covers(failed.Receipt, p, failed.Observed)) {
		return ErrIncident
	}
	if p.Environment != "production" || !p.Production || !p.PermitRollback || !p.SchemaCompatible || !failed.Receipt.Match(current) || failed.Valid(current) || !good.Valid(prior) || prior.Profile.Hash() != p.Hash() || prior.Release == current.Release || good.Observed > failed.Receipt.At {
		return ErrIncident
	}

	return nil
}

// Recover is a single, gated rollback. A transport error never authorizes
// another write. A known-good version must be verified again after restore.
func Recover(ctx context.Context, d Deployer, current, prior Plan, failed, good Evidence) (Receipt, error) {
	if d == nil || ValidateRecovery(current, prior, failed, good, time.Now()) != nil {
		return Receipt{}, ErrIncident
	}
	r, e := d.Rollback(ctx, failed.Receipt, good.Receipt, domain.Key("rollback", failed.Receipt.ID, good.Receipt.ID))
	if e != nil || !r.Match(prior) {
		return Receipt{}, ErrIncident
	}
	v, e := d.Verify(ctx, r)
	if e != nil || !v.Valid(prior) || v.Receipt != r {
		return Receipt{}, ErrIncident
	}
	return r, nil
}
