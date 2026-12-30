package console

import (
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/phase"
	"github.com/obahamondev/Minka/internal/workflow"
)

// A project may name a private binding only by an installation alias. No
// login credential, executable, arbitrary URL or production switch is accepted.
type Config struct {
	Tracker     string   `json:"tracker"`
	Binding     string   `json:"binding,omitempty"`
	Scope       string   `json:"scope,omitempty"`
	Repository  string   `json:"repository"`
	Branch      string   `json:"branch"`
	Base        string   `json:"base_sha"`
	Model       string   `json:"model"`
	Target      string   `json:"target"`
	Build       string   `json:"build"`
	Approval    string   `json:"approval"`
	MaxTurns    int      `json:"max_turns"`
	MaxSeconds  int      `json:"max_seconds"`
	MaxTokens   int64    `json:"max_tokens"`
	MaxCloudUSD int64    `json:"max_cloud_usd"`
	Checks      []string `json:"allowed_checks"`
	Files       []string `json:"allowed_files"`
}
type Plan struct {
	Version  int64  `json:"version"`
	Config   Config `json:"config"`
	Digest   string `json:"digest"`
	Workflow string `json:"workflow_digest"`
}

var slug = regexp.MustCompile("^[A-Za-z0-9][a-zA-Z0-9_.-]{0,99}$")

func list(xs []string, n int, ok func(string) bool) bool {
	if len(xs) == 0 || len(xs) > n {
		return false
	}
	for i, x := range xs {
		if !ok(x) || slices.Contains(xs[:i], x) {
			return false
		}
	}
	return true
}
func repoName(v string) bool {
	owner, repo, ok := strings.Cut(v, "/")
	return ok && domain.ID(v) && slug.MatchString(owner) && slug.MatchString(repo)
}
func branchName(v string) bool {
	if !domain.ID(v) || strings.HasSuffix(v, "/") || v == "HEAD" {
		return false
	}
	for _, part := range strings.Split(v, "/") {
		if !slug.MatchString(part) || strings.HasSuffix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return true
}

func (cfg Config) graph(base workflow.Workflow) (workflow.Workflow, error) {
	b := base.Defaults.Budget
	raw, _ := json.Marshal(cfg)
	if domain.Sensitive(raw) || !repoName(cfg.Repository) || !branchName(cfg.Branch) || !domain.SHA(cfg.Base) || !slug.MatchString(cfg.Model) || !slug.MatchString(cfg.Build) ||
		!slices.Contains([]string{"local", "lambda", "ecs-fargate", "vercel"}, cfg.Target) || cfg.Approval != "manual" ||
		!list(cfg.Checks, 32, func(s string) bool { return slug.MatchString(s) && domain.ID(s) }) || !list(cfg.Files, 64, phase.SafePath) {
		return base, domain.ErrInvalid
	}
	switch cfg.Tracker {
	case "local":
		if cfg.Binding != "" || cfg.Scope != "" {
			return base, domain.ErrDenied
		}
	case "github", "jira", "linear", "notion", "slack":
		if !slug.MatchString(cfg.Binding) || !domain.ID(cfg.Scope) || cfg.Tracker == "github" && !repoName(cfg.Scope) {
			return base, domain.ErrInvalid
		}
	default:
		return base, domain.ErrInvalid
	}
	if b.Tokens == nil || cfg.MaxTokens < 1 || cfg.MaxTokens > *b.Tokens || cfg.MaxTurns < 1 || cfg.MaxTurns > b.Turns || cfg.MaxSeconds < 1 || cfg.MaxSeconds > b.Seconds || cfg.MaxCloudUSD != 0 {
		return base, domain.ErrDenied
	}
	b.Tokens = &cfg.MaxTokens
	b.Turns = cfg.MaxTurns
	b.Seconds = cfg.MaxSeconds
	b.Spend = 0
	base.Defaults.Budget = b
	return base, base.Validate()
}
func (p Plan) policy(project string, g workflow.Workflow) phase.Policy {
	return phase.Policy{Project: project, Base: p.Config.Base, Target: p.Config.Target, AllowedFiles: p.Config.Files, AllowedChecks: p.Config.Checks, Budget: g.Defaults.Budget}
}
func (q *request) makePlan(v int64, cfg Config) (Plan, error) {
	g, e := cfg.graph(q.c.graph)
	if e != nil {
		return Plan{}, e
	}
	return Plan{v, cfg, domain.Key("console.policy.v1", q.w, q.p, v, cfg, g.Hash()), g.Hash()}, nil
}
func (q *request) plan(version int64) (Plan, error) {
	var raw []byte
	var v int64
	var digest string
	e := q.tx.QueryRow(`SELECT l.version,l.config,l.digest FROM plans l JOIN projects p ON l.workspace=p.workspace AND l.project=p.id
 WHERE l.workspace=? AND l.project=? AND l.version=CASE WHEN ?=0 THEN p.version ELSE ? END`, q.w, q.p, version, version).Scan(&v, &raw, &digest)
	if e != nil {
		return Plan{}, e
	}
	var cfg Config
	if domain.Strict(raw, &cfg) != nil {
		return Plan{}, domain.ErrCorrupt
	}
	p, e := q.makePlan(v, cfg)
	if e != nil || digest != p.Digest {
		return Plan{}, domain.ErrStale
	}
	return p, nil
}

type configInput struct {
	Expected *int64 `json:"expected_version"`
	Config   Config `json:"config"`
	Preview  string `json:"preview_digest,omitempty"`
	Reason   string `json:"justification,omitempty"`
	Accepted bool   `json:"accepted,omitempty"`
}

func configure(q *request) (any, error) {
	var input configInput
	if q.decode(&input) != nil || input.Expected == nil || *input.Expected < 0 {
		return nil, domain.ErrInvalid
	}
	if only := q.c.bindings.readerSession(); only != nil {
		cfg, g := input.Config, only.grant
		if *input.Expected != 0 || cfg.Target != "local" || cfg.MaxCloudUSD != 0 || cfg.Tracker != "github" || cfg.Scope != g.Scope || cfg.Binding != g.Alias || cfg.Repository != g.Scope || cfg.Branch != g.Branch || cfg.Base != g.Base {
			return nil, domain.ErrDenied
		}
	}
	if *input.Expected > 0 {
		return q.confirmPolicy(input)
	}
	// The first, manual, zero-spend policy establishes a project. It can
	// never replace an existing revision, even under a new idempotency key.
	if input.Preview != "" || input.Reason != "" || input.Accepted {
		return nil, domain.ErrInvalid
	}
	plan, e := q.makePlan(1, input.Config)
	if e != nil {
		return nil, e
	}
	return q.pinPlan(plan, q.who.User.ID)
}

func (q *request) pinPlan(plan Plan, author string) (object, error) {
	var next int64
	e := q.tx.QueryRow("UPDATE projects SET version=version+1 WHERE workspace=? AND id=? AND version=? RETURNING version", q.w, q.p, plan.Version-1).Scan(&next)
	if errors.Is(e, sql.ErrNoRows) {
		return nil, domain.ErrStale
	}
	if e != nil {
		return nil, e
	}
	raw, _ := json.Marshal(plan.Config)
	if _, e = q.tx.Exec("INSERT INTO plans VALUES(?,?,?,?,?,?,?)", q.w, q.p, next, author, raw, plan.Digest, q.now); e != nil {
		return nil, e
	}
	action := "preview_ticket"
	state := "local_only"
	if plan.Config.Tracker != "local" {
		action = "connect_tracker"
		state = "connection_required"
	}
	return object{"plan": plan, "tracker_state": state, "next": action, "worker_authorized": false, "repository_verified": false}, q.emit(0, "policy_pinned", "intake", state, plan.Digest)
}
