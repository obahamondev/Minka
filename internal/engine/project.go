package engine

import (
	"encoding/json"
	"fmt"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/phase"
	"github.com/obahamondev/Minka/internal/release"
	"github.com/obahamondev/Minka/internal/store"
	"github.com/obahamondev/Minka/internal/tracker"
	"github.com/obahamondev/Minka/internal/workflow"
	"slices"
	"strings"
)

// Project is non-secret configuration reviewed outside a ticket. Compile
// returns a static fingerprint and never probes or provisions a service.
type Project struct {
	Workspace                                         string `json:",omitempty"`
	Policy                                            phase.Policy
	Source, Repository                                tracker.Binding
	Review                                            tracker.ReviewPolicy
	Protocol, Model, Effort, Account, Worker, Checker string
	Build, IssuerPolicy                               string
	Stage                                             release.Profile
	Production                                        *release.Profile
}
type ProjectCheck struct {
	Project, Mode, Provider, Target, WorkflowHash, PolicyHash, DeliveryHash, RunProfileHash string
	RoleSchemas                                                                             map[string]string
	MaximumSpendMicros, QuotedMicros, RollbackReserveMicros                                 int64
	ProductionEnabled, Authorized                                                           bool
}
type binding struct {
	policy  AgentPolicy
	config  DeliveryPolicy
	profile store.Profile
}

func (p Project) Check(w workflow.Workflow) (ProjectCheck, error) {
	b, e := p.compile(w)
	if e != nil {
		return ProjectCheck{}, e
	}
	x := ProjectCheck{Project: p.Policy.Project, Mode: w.Mode, Provider: w.Provider, Target: p.Policy.Target, WorkflowHash: w.Hash(), PolicyHash: b.profile.Policy, DeliveryHash: b.profile.Version, RunProfileHash: domain.Key(b.profile), MaximumSpendMicros: p.Policy.Budget.Spend * 1000000, QuotedMicros: *b.config.Stage.CostMicros, ProductionEnabled: b.config.Production != nil, RoleSchemas: map[string]string{}}
	if b.config.Production != nil {
		x.QuotedMicros += *b.config.Production.CostMicros
		if b.config.Production.PermitRollback {
			x.RollbackReserveMicros = *b.config.Production.CostMicros
		}
	}
	for name, role := range b.policy.Roles {
		x.RoleSchemas[name] = domain.Hash(role.Schema)
	}
	return x, nil
}

func (p Project) compile(w workflow.Workflow) (binding, error) {
	var zero binding
	invalid := func(area string) (binding, error) { return zero, fmt.Errorf("project %s: %w", area, domain.ErrDenied) }
	if w.Validate() != nil || w.Mode != "preview" && w.Mode != "production" || (w.Mode == "production") != (p.Production != nil) {
		return invalid("workflow")
	}
	raw, e := json.Marshal(p)
	if e != nil || domain.Sensitive(raw) {
		return invalid("sensitive settings")
	}
	if p.Workspace != "" && !domain.ID(p.Workspace) {
		return invalid("workspace")
	}
	k := p.Policy
	if !domain.ID(k.Project) || !domain.SHA(k.Base) || len(k.AllowedFiles) == 0 || len(k.AllowedChecks) == 0 || !unique(k.AllowedFiles, phase.SafePath) || !unique(k.AllowedChecks, domain.ID) || !domain.ID(p.Build) {
		return invalid("scope")
	}
	if k.LowRiskAuto || domain.Key(k.Budget) != domain.Key(w.Defaults.Budget) || k.Budget.Turns < 5 {
		return invalid("manual gates or budget")
	}
	if !domain.ID(p.Protocol) || !domain.Digest(p.Worker) || !domain.Digest(p.Checker) || p.Worker == p.Checker || !domain.ID(p.Model) || !domain.ID(p.Account) || !slices.Contains([]string{"low", "medium", "high"}, p.Effort) {
		return invalid("worker")
	}
	if w.Provider == "codex" && p.Protocol != "app-server.v2" {
		return invalid("protocol")
	}
	for _, b := range []tracker.Binding{p.Source, p.Repository} {
		if _, e := (tracker.Client{Binding: b}).Source(); e != nil || b.Project != k.Project || b.AllowComments || b.PublisherID != 0 {
			return invalid("read-only bindings")
		}
	}
	if p.Repository.Provider != "github" || p.Source.ID == p.Repository.ID && domain.Key(p.Source) != domain.Key(p.Repository) {
		return invalid("repository identity")
	}
	if !domain.ID(p.Review.Base) || len(p.Review.Checks) == 0 || len(p.Review.Checks) > 99 || !unique(p.Review.Reviewers, positive) || !unique(p.Review.Mergers, positive) {
		return invalid("review policy")
	}
	seen := map[string]bool{}
	for _, c := range p.Review.Checks {
		if c.AppID <= 0 || c.Name == "" || len(c.Name) > 255 || strings.TrimSpace(c.Name) != c.Name || strings.ContainsAny(c.Name, "\n\r\x00") || seen[c.Name] {
			return invalid("required checks")
		}
		seen[c.Name] = true
	}
	roles, e := projectRoles(k, p.Build)
	if e != nil {
		return zero, e
	}
	policy := AgentPolicy{Workspace: p.Workspace, Model: p.Model, Effort: p.Effort, Account: p.Account, Worker: p.Worker, RunnerDigest: p.Checker, Project: k, Roles: roles, Integration: domain.Key(w.Provider, p.Protocol, p.Source, p.Repository, p.Review)}
	pin := domain.Key(policy)
	config := DeliveryPolicy{Stage: p.Stage, Build: p.Build, IssuerPolicy: p.IssuerPolicy, Binding: p.Repository.ID, Scope: domain.Key(p.Repository)}
	targets := []*release.Profile{&config.Stage}
	if p.Production != nil {
		prod := *p.Production
		config.Production = &prod
		targets = append(targets, &prod)
	}
	remaining := k.Budget.Spend * 1_000_000
	for _, t := range targets {
		if t.Policy != "" && t.Policy != pin {
			return invalid("stale policy")
		}
		t.Policy = pin
		if t.Project != k.Project || t.Target != k.Target || t.Target == "fixture" || t.Validate() != nil || t.CostMicros == nil || *t.CostMicros > remaining || *t.CapMicros > k.Budget.Spend*1_000_000 || t.ObservationSeconds >= int64(k.Budget.Seconds) {
			return invalid("destination or cost")
		}
		remaining -= *t.CostMicros
	}
	if config.Production != nil && config.Production.PermitRollback && (!config.Production.SchemaCompatible || *config.Production.CostMicros > remaining) {
		return invalid("rollback safety or cost")
	}
	profile := store.Profile{Project: k.Project, Version: config.Version(), Policy: pin, Base: k.Base, Build: p.Build, Target: k.Target, Scenario: "reviewed"}
	if !profile.Valid() || !config.matches(&store.Run{Profile: profile, Workflow: w, Item: domain.Item{Project: k.Project}}) {
		return invalid("release profile")
	}
	return binding{policy, config, profile}, nil
}
func positive(n int64) bool { return n > 0 }
func unique[T comparable](items []T, valid func(T) bool) bool {
	if len(items) == 0 || len(items) > 256 {
		return false
	}
	seen := map[T]bool{}
	for _, i := range items {
		if seen[i] || !valid(i) {
			return false
		}
		seen[i] = true
	}
	return true
}
