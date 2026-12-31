//go:build linux

// Package handoff compares an existing admission with the bounded Linux
// pilot. It has no transport, writer, signing key or activation switch.
package handoff

import (
	"context"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/obahamondev/Minka"
	"github.com/obahamondev/Minka/internal/codexpilot"
	"github.com/obahamondev/Minka/internal/console"
	"github.com/obahamondev/Minka/internal/design"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/portable"
	"github.com/obahamondev/Minka/internal/worker"
	"github.com/obahamondev/Minka/internal/workflow"
	"github.com/obahamondev/Minka/internal/workspace"
)

const (
	schema   = "minka.handoff.review.v1"
	proposal = "sha256:9719d114f9428f49e55eacb2e9175cf502e354651c0f336047fcc509c1f1f8cd"
	// Every instruction-bearing field must be accounted for. Never pick one
	// convenient sentence from a free-form ticket or substitute the sample.
	boundedContext = "Loopback Go HTTP service. No storage, network calls or deployment."
)

// Inquiry contains selectors, not assertions about a grant or a worker.
type Inquiry struct {
	State, Bindings, Profile, Operator, Expect string
	Scope                                      console.AdmissionScope
}

// Receipt can be compared across restarts. Its key is the original inbox
// delivery. Its digest also binds the review destination and evidence. No
// time of invocation, identity string, tracker text or private path escapes.
type Receipt struct {
	Schema              string `json:"schema"`
	Proposal            string `json:"proposal_digest"`
	Controller          string `json:"controller_sha"`
	Status              string `json:"status"`
	ExecutionAuthorized bool   `json:"execution_authorized"`
	LiveVerified        bool   `json:"live_verified"`
	From                string `json:"source_profile"`
	To                  string `json:"destination_profile"`
	Scope               string `json:"scope_digest"`
	Members             string `json:"membership_digest"`
	Operator            string `json:"operator_reference"`
	Revision            int64  `json:"revision"`
	RevisionDigest      string `json:"revision_digest"`
	Draft               string `json:"draft_digest"`
	Source              string `json:"provider_observation"`
	Read                string `json:"read_evidence"`
	Delivery            string `json:"delivery"`
	Run                 string `json:"admission_run"`
	Admission           string `json:"admission_evidence"`
	PolicyVersion       int64  `json:"policy_version"`
	Policy              string `json:"source_policy"`
	Workflow            string `json:"source_graph"`
	Destination         string `json:"destination_digest"`
	Roles               string `json:"destination_policy"`
	Graph               string `json:"destination_graph"`
	Base                string `json:"base_sha"`
	Checkout            string `json:"checkout_reference"`
	Checks              string `json:"independent_tests_digest"`
	Budget              string `json:"budget_digest"`
	ValidUntil          int64  `json:"expires_utc_seconds"`
	Digest              string `json:"review_digest,omitempty"`
}

func (r Receipt) digest() string {
	r.Digest = ""
	return domain.Key(schema, r)
}

// The material used by the evidence consistency checks stays private.
type review struct {
	receipt                                      Receipt
	created                                      int64
	contract                                     codexpilot.ReviewContract
	scope                                        design.Scope
	creator, reviewer, workerImage, checkerImage string
}

func separate(names ...string) bool {
	var roots []string
	for _, name := range names {
		path, e := filepath.Abs(name)
		if e != nil || name == "" || path == "/" {
			return false
		}
		for _, root := range roots {
			if path == root || strings.HasPrefix(path, root+"/") || strings.HasPrefix(root, path+"/") {
				return false
			}
		}
		roots = append(roots, path)
	}
	return true
}

// Inspect has only one successful outcome, a disabled review. The worker
// profile is read as metadata. Do not dial its socket, even for a probe.
func Inspect(ctx context.Context, q Inquiry) (Receipt, error) {
	r, err := inspect(ctx, q)
	return r.receipt, err
}

func inspect(ctx context.Context, q Inquiry) (review, error) {
	var none review
	sha := portable.ControllerRevision()
	if !domain.SHA(sha) || !domain.Digest(q.Operator) || q.Expect != "" && !domain.Digest(q.Expect) {
		return none, domain.ErrInvalid
	}
	// Reject path overlap before parsing any worker metadata. In
	// particular a tracker .ref must never be opened as the profile.
	if !separate(q.State, q.Bindings, q.Profile) {
		return none, domain.ErrDenied
	}
	p, err := worker.Read(q.Profile)
	if err != nil || !separate(q.State, q.Bindings, q.Profile, p.Socket, p.WorkDir, p.CheckerRoot) || p.Project != q.Scope.Project {
		return none, domain.ErrDenied
	}
	source, err := console.ReadClosedAdmission(ctx, q.State, q.Bindings, q.Scope)
	if err != nil {
		return none, err
	}
	r, err := compile(source, p, q.Operator, sha)
	if err != nil {
		return none, err
	}
	current, err := worker.Read(q.Profile)
	if err != nil || current != p || r.receipt.ValidUntil <= time.Now().Unix() || ctx.Err() != nil ||
		q.Expect != "" && q.Expect != r.receipt.Digest {
		return none, domain.ErrStale
	}
	return r, nil
}

func compile(src console.AdmissionReview, p worker.Profile, operator, sha string) (review, error) {
	var none review
	s, t, plan, ledger := src.Scope, src.Ticket, src.Policy, src.Ledger
	cfg, d := plan.Config, t.Draft
	if !domain.SHA(sha) || !domain.Digest(operator) || s.Creator == s.Reviewer || cfg.Model != p.Model || p.Project != s.Project ||
		t.Creator != s.Creator || t.Scope.Workspace != s.Workspace || t.Scope.Project != s.Project || t.Scope.Ticket != s.Ticket ||
		t.Scope.Revision != s.Revision || s.Revision < 1 || t.Digest != s.RevisionDigest || t.PolicyVersion != plan.Version ||
		ledger.Run != t.Run || ledger.Delivery != domain.Key("admission.v1", t.Digest) || t.State != "queued" ||
		t.Issue == nil || t.Import == nil || t.Import.State != "ready" || !t.Issue.DependenciesClear ||
		cfg.Tracker != "github" || cfg.Approval != "manual" || cfg.Build != "go-binary" || cfg.Target != "local" ||
		d.Context != boundedContext || len(d.Requirements) != 1 || cfg.MaxCloudUSD != 0 || cfg.MaxTurns != 2 {
		return none, domain.ErrDenied
	}
	for _, v := range []string{src.Members, src.Read, src.Source, t.Digest, ledger.Evidence, ledger.Run, ledger.Pin, plan.Workflow, plan.Digest} {
		if !domain.Digest(v) {
			return none, domain.ErrInvalid
		}
	}
	// Keep the admission graph and its policy intact. Compute a distinct
	// comparison graph using the lower project limits and zero rework.
	w, err := workflow.Parse(minka.PilotWorkflow())
	if err != nil || w.Mode != "pilot" || cfg.MaxSeconds > w.Defaults.Budget.Seconds || w.Defaults.Budget.Tokens == nil ||
		cfg.MaxTokens > *w.Defaults.Budget.Tokens {
		return none, domain.ErrBudget
	}
	w.Defaults.Budget.Tokens = &cfg.MaxTokens
	w.Defaults.Budget.Seconds = cfg.MaxSeconds
	if w.Validate() != nil {
		return none, domain.ErrBudget
	}
	revision := "r" + strconv.FormatInt(s.Revision, 10)
	pins := codexpilot.Config{Model: p.Model, Effort: p.Effort, Account: p.Account, WorkerDigest: p.WorkerDigest,
		Checker: workspace.Checker{Toolchain: p.Toolchain, ImageDigest: p.CheckerDigest}}
	c, err := codexpilot.DescribeReview(s.Project, revision, d.Requirements[0], w.Defaults.Budget, pins)
	if err != nil || len(c.Criteria) != len(d.Criteria) || cfg.Base != c.Limits.Base ||
		!slices.Equal(cfg.Files, c.Limits.AllowedFiles) || !slices.Equal(cfg.Checks, c.Limits.AllowedChecks) {
		return none, domain.ErrDenied
	}
	for i, criterion := range c.Criteria {
		if criterion.Expected != d.Criteria[i] {
			return none, domain.ErrDenied
		}
	}
	r := Receipt{
		Schema: schema, Proposal: proposal, Controller: sha, Status: "disabled", From: "console-v1", To: "codex-pilot-v1",
		Scope: domain.Key("handoff.scope.v1", s), Members: src.Members, Operator: operator, Revision: s.Revision, RevisionDigest: t.Digest,
		Draft: domain.Key("handoff.draft.v1", d), Source: src.Source, Read: src.Read, Delivery: ledger.Delivery, Run: ledger.Run,
		Admission: ledger.Evidence, PolicyVersion: plan.Version, Policy: plan.Digest, Workflow: plan.Workflow,
		Destination: domain.Key("handoff.destination.v1", p, c.Limits, c.Criteria), Roles: c.Policy, Graph: w.Hash(),
		Base: cfg.Base, Checkout: domain.Key("handoff.checkout.v1", cfg.Repository, cfg.Branch, cfg.Base, p.WorkDir, ledger.Pin),
		Checks: c.Tests, Budget: domain.Key("handoff.budget.v1", c.Limits.Budget), ValidUntil: min(ledger.Deadline, src.ReadExpires),
	}
	r.Digest = r.digest()
	// This is a review scope, deliberately distinct from a standalone pilot.
	// It cannot be passed to a worker as a profile, lease or gate subject.
	scope := design.Scope{Workspace: s.Workspace, Project: s.Project, Ticket: s.Ticket, Revision: revision, Input: r.Digest, Policy: r.Roles}
	if !scope.Valid() || r.ValidUntil <= ledger.Created || ledger.Created < 1 {
		return none, domain.ErrStale
	}
	return review{receipt: r, created: ledger.Created, contract: c, scope: scope, creator: s.Creator, reviewer: s.Reviewer, workerImage: p.WorkerDigest, checkerImage: p.CheckerDigest}, nil
}
