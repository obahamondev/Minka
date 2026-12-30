// Package localrun is the offline deterministic review profile. Its journal,
// synthetic identities and receipts are disjoint from worker and provider grants.
package localrun

import (
	"bytes"
	"fmt"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/design"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/phase"
	"github.com/obahamondev/Minka/internal/pilot"
)

const (
	Profile    = "local-review-v1"
	project    = "readiness"
	creator    = "creator"
	reviewer   = "reviewer"
	controller = "controller"
	reviewTTL  = 15 * time.Minute
	workTTL    = 180 * time.Second
	releaseTTL = 180 * time.Second
)

var (
	titlePattern  = regexp.MustCompile("^[[:alnum:]ÁÉÍÓÚÜÑáéíóúüñ][[:alnum:]ÁÉÍÓÚÜÑáéíóúüñ ._()-]{2,79}$")
	routePattern  = regexp.MustCompile("^/[a-z][a-z0-9_-]{0,40}$")
	valuePattern  = regexp.MustCompile("^[a-z][a-z0-9_-]{0,23}$")
	ticketPattern = regexp.MustCompile("^LAB-[1-9][0-9]{0,8}$")
)

type Draft struct {
	Title  string `json:"title"`
	Path   string `json:"path"`
	Status string `json:"status"`
}
type ProfileInfo struct {
	Contract  string `json:"contract"`
	Workspace string `json:"workspace"`
	Project   string `json:"project"`
	Operator  string `json:"operator"`
	Base      string `json:"base"`
	Toolchain string `json:"toolchain"`
	Platform  string `json:"platform"`
}

func profile(workspace, rev, base string) ProfileInfo {
	return ProfileInfo{Profile, workspace, project, rev, base, runtime.Version(), runtime.GOOS + "/" + runtime.GOARCH}
}

type Preview struct {
	Draft       Draft             `json:"draft"`
	Origin      *Origin           `json:"origin,omitempty"`
	Requirement string            `json:"requirement"`
	Triage      phase.Triage      `json:"triage"`
	Checks      []pilot.Criterion `json:"checks"`
	TestHash    string            `json:"test_hash"`
	Pin         string            `json:"pin"`
}
type Document struct {
	Preview
	Scope     design.Scope `json:"scope"`
	Manifest  string       `json:"manifest"`
	Archive   string       `json:"archive"`
	Artifacts int          `json:"artifacts"`
}
type review struct {
	doc     Document
	plan    pilot.Plan
	item    domain.Item
	content artifacts.Bundle
	zip     []byte
}

func (d Draft) item(p ProfileInfo, ticket string, rev int, at time.Time) (domain.Item, error) {
	if !titlePattern.MatchString(d.Title) || strings.TrimSpace(d.Title) != d.Title || !design.Text(d.Title, 80) || !routePattern.MatchString(d.Path) || !valuePattern.MatchString(d.Status) ||
		!ticketPattern.MatchString(ticket) || rev < 1 || p.Contract != Profile || p.Project != project || !domain.SHA(p.Base) || !domain.ID(p.Workspace) || !domain.SHA(p.Operator) {
		return domain.Item{}, domain.ErrInvalid
	}
	i := domain.Item{Ref: domain.Ref{Binding: p.Workspace, Native: ticket}, Project: p.Project, External: ticket, Revision: fmt.Sprintf("v%d", rev), Updated: at, Title: d.Title, Body: "GET " + d.Path + " returns 200 with a JSON status of " + d.Status, DependenciesKnown: true, State: "ready", Dispatchable: true}
	return i, i.Validate()
}
func (d Draft) preview(p ProfileInfo) (Preview, error) {
	return d.fromSource(p, nil)
}
func (d Draft) fromSource(p ProfileInfo, origin *Origin) (Preview, error) {
	if origin != nil && !origin.valid(d) {
		return Preview{}, domain.ErrDenied
	}
	i, err := d.item(p, "LAB-1", 1, time.Unix(1, 0).UTC())
	if err != nil {
		return Preview{}, err
	}
	tests, err := pilot.LocalTests(i)
	if err != nil {
		return Preview{}, err
	}
	checks, err := pilot.Contract(i)
	if err != nil {
		return Preview{}, err
	}
	triage := phase.Triage{Route: "implement", Type: "feature", Priority: "P2", Risk: "low", Estimate: "small", Scope: []string{"main.go"}, Excluded: []string{"external network", "persistent data", "model calls"}, Evidence: []string{i.Body}, Dependencies: []string{}, Questions: []string{}}
	if route, err := triage.RouteFor(i); err != nil || route != "implement" {
		return Preview{}, domain.ErrDenied
	}
	out := Preview{Draft: d, Origin: origin, Requirement: i.Body, Triage: triage, Checks: checks, TestHash: domain.Hash(tests)}
	out.Pin = domain.Key("local.preview.v1", p, out)
	return out, nil
}

// The review package and independent tests are fixed before a candidate exists.
// Only the typed path and value become literals in generated code.
func compileReview(p ProfileInfo, d Draft, ticket string, rev int, at time.Time) (review, error) {
	return reviewFrom(p, d, ticket, rev, at, nil)
}
func reviewFrom(p ProfileInfo, d Draft, ticket string, rev int, at time.Time, origin *Origin) (review, error) {
	v, err := d.fromSource(p, origin)
	if err != nil {
		return review{}, fmt.Errorf("preview: %w", err)
	}
	i, err := d.item(p, ticket, rev, at)
	if err != nil {
		return review{}, fmt.Errorf("ticket: %w", err)
	}
	budget := domain.Budget{Turns: 1, Attempts: 1, Seconds: int(workTTL / time.Second)}
	plan, err := pilot.Specify(i, budget)
	if err != nil {
		return review{}, fmt.Errorf("plan: %w", err)
	}
	request := v.Checks[0].Request
	ids := []string{"AC-01", "AC-02", "AC-03"}
	output := "Return HTTP 200 with JSON status " + d.Status + " and prevent caching."
	graph := design.Graph{
		Nodes: []design.Node{
			{ID: "probe", Kind: "client", Tech: "go", Label: "Health probe", Purpose: "Independently check the running process.", Boundary: "Local controller", Status: "planned", Requirements: ids, Sources: []string{"policy"}},
			{ID: "api", Kind: "api", Tech: "go", Label: "Readiness API", Purpose: output, Boundary: "Loopback", Interface: request, Status: "planned", Requirements: ids, Sources: []string{"requirement", "interface"}},
		},
		Edges: []design.Edge{{ID: "readiness", From: "probe", To: "api", Kind: "api", Protocol: "HTTP", Endpoint: request, Purpose: "Verify status and response shape.", Security: "Only the inherited loopback socket.", Retry: "No automatic launch retry.", Requirements: ids}},
	}
	model := design.Model{Schema: design.Schema, Stateless: true, Stores: []design.Store{}, Questions: []design.Question{}, Architecture: graph,
		Overview: design.Overview{Summary: "Give the operator an observable signal from a temporary service.", Actors: []string{"Local operator"}, Journeys: []design.Journey{{ID: "check", Actor: "Local operator", Capability: "Verify readiness and reject invalid requests.", Input: request, Output: output, Requirements: ids, Nodes: []string{"probe", "api"}}}}}
	files := []string{"main.go"}
	contract := phase.Design{Review: model, Project: p.Project, Revision: i.Revision, Base: p.Base, Requirement: i.Body, Outcome: output, Risk: "low",
		Rollout: "Approve a verified package for one temporary loopback process.", Rollback: "Close the process and confirm the assigned port is closed.",
		Runtime: "go", Artifact: "binary", Build: "go-binary", Target: "local", Staging: "local", Data: "none", Migration: "none",
		Security: "No model calls, credentials, storage, external network or public listener.", Availability: "Stop after three minutes or when the parent exits.",
		Decision: "Use the Go standard library and one inherited local socket.", Alternatives: []string{"A proxy would introduce a second process."},
		NonGoals: []string{"External release, dependency health and provider access are excluded."}, Interfaces: []string{request},
		Tasks: []phase.Task{{ID: "implement", Needs: []string{}, Files: files, Criteria: ids}}, Budget: budget}
	policy := phase.Policy{Project: p.Project, Base: p.Base, Target: "local", Budget: budget, AllowedFiles: files}
	for _, c := range v.Checks {
		expected := fmt.Sprintf("HTTP %d", c.Code)
		switch c.Code {
		case 200:
			expected += " application/json status=" + d.Status + " no-store"
		case 405:
			expected += " Allow GET"
		}
		contract.Criteria = append(contract.Criteria, phase.Criterion{ID: c.ID, Input: c.Request, Expected: expected, Environment: "local", Check: c.Check})
		policy.AllowedChecks = append(policy.AllowedChecks, c.Check)
	}
	compiled, err := contract.Compile(policy)
	if err != nil {
		return review{}, fmt.Errorf("compile: %w", err)
	}
	s := design.Scope{Workspace: p.Workspace, Project: p.Project, Ticket: ticket, Revision: i.Revision, Input: domain.Key(i), Policy: domain.Key(Profile, p, v.Pin, policy, design.Renderer)}
	b := artifacts.Bundle{}
	man, err := compiled.WriteReview(b, s)
	if err != nil {
		return review{}, fmt.Errorf("render: %w", err)
	}
	pin := man.Digest()
	if checked, e := phase.VerifyReview(b, policy, s); e != nil || pin != checked.Digest() || len(man.Files) != 10 {
		return review{}, domain.ErrCorrupt
	}
	z, err := design.Archive(b, s, pin)
	if err != nil {
		return review{}, fmt.Errorf("archive: %w", err)
	}
	if _, err = design.VerifyArchive(bytes.NewReader(z), pin); err != nil {
		return review{}, fmt.Errorf("verify: %w", err)
	}
	return review{doc: Document{Preview: v, Scope: s, Manifest: pin, Archive: domain.Hash(z), Artifacts: len(man.Files)}, item: i, plan: plan, content: b, zip: z}, nil
}
