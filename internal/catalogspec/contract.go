// Package catalogspec compiles the CAT-18 design review. It has no agent,
// filesystem, deployment, migration or ticket-admission capability.
package catalogspec

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/design"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/phase"
)

const (
	requirement = "Plan a private synthetic catalog on dedicated Vercel and Supabase projects. Serve static HTML and a same-origin Go API. Validate a private session or user bearer with Supabase Auth and forward only the caller's authorization to PostgREST and Storage. Enforce owner RLS on public.catalog_items and the private catalog-files bucket at owner/item/file.txt. Accept JSON name (1 to 100 characters) and description (1 to 1000 characters) and one multipart text upload in field file (1 to 65536 UTF-8 bytes). Allow test login and logout without registration. Run the Go net/http server on PORT. Preserve rows and files across refresh and redeploy."
	Prompt      = "Write a proposed design for CAT-18 v1. " + requirement +
		" Return only JSON with four short English strings. Summary describes the user journey. Outcome describes the intended result. Decision explains the same-origin design. Alternative gives a tradeoff. Each field is plain text, at most 140 characters. No names of individuals, links, code, tools, credentials, verification claims or calculations. Do not execute any commands or contact services."
	maxTokens       int64 = 30000
	narrativeFields       = "Summary Outcome Decision Alternative"
)

// A new value on each call keeps returned byte slices independent. The date is
// the contract revision date, not the timestamp of a provider observation.
func item() domain.Item {
	return domain.Item{
		Ref: domain.Ref{Binding: "portable:catalog", Native: "CAT-18"}, Project: "catalog", External: "CAT-18", Revision: "v1",
		Updated: time.Date(2026, time.December, 29, 0, 0, 0, 0, time.UTC),
		Title:   "Private catalog with one text file per item",
		Body:    requirement + " Required interfaces include " + strings.Join(interfaces(), ", ") + ". Require separate review for the additive SQL migration and release.",
		State:   "blocked", Dispatchable: false, DependenciesKnown: true,
		BlockedBy: []domain.Ref{{Binding: "portable:pilot", Native: "PILOT-42"}},
	}
}

// Ticket returns the canonical, synthetic intake record. A separate controller
// must verify the pilot and authorize any later model invocation.
func Ticket() []byte {
	raw, _ := json.Marshal(item())
	return raw
}

// TicketHash pins the canonical bytes. A changed intake contract requires
// an explicit revision and a fresh review. Compile checks this pin again.
const TicketHash = "sha256:eba8c1aaf2bfd1eb6d9fb7d447868504b8d2528e85f538c97ee24e7840fe87af"

// Schema describes the entire untrusted response. Technical scope, identities,
// budgets and approval fields are controlled by the compiler.
func Schema() json.RawMessage {
	fields := strings.Fields(narrativeFields)
	properties := map[string]any{}
	for _, f := range fields {
		properties[f] = map[string]any{"type": "string", "minLength": 1, "maxLength": 140}
	}
	b, _ := json.Marshal(map[string]any{"type": "object", "required": fields, "properties": properties, "additionalProperties": false})
	return b
}

var unsupported = regexp.MustCompile(`(?i)\b(deployed|published|approved|certified|verified|passed|production[- ]ready|service[- ]role|password|secret|credentials?)\b`)

func narrative(raw []byte) (map[string]string, error) {
	var fields map[string]string
	if len(raw) > 4096 || domain.Strict(raw, &fields) != nil || len(fields) != 4 {
		return nil, domain.ErrInvalid
	}
	for _, key := range strings.Fields(narrativeFields) {
		s := fields[key]
		if !design.Text(s, 140) || s != strings.TrimSpace(s) || strings.ContainsAny(s, "{}<>[]@#*`|\\") || unsupported.MatchString(s) {
			return nil, domain.ErrInvalid
		}
	}
	return fields, nil
}

func budget() domain.Budget {
	tokens := maxTokens
	return domain.Budget{Turns: 2, Attempts: 1, Seconds: 1800, Tokens: &tokens, Spend: 0}
}

// The infrastructure is input to independent review. Only the final four
// files belong to the Development turn. Paths are relative to this Go module.
func tasks(paths []string) ([]phase.Task, error) {
	work := []phase.Task{
		{ID: "review-schema", Needs: []string{}, Files: []string{"supabase/migrations/20261229063118_catalog_items.sql"}, Criteria: ids(3, 5, 9, 10, 11, 12)},
		{ID: "review-storage", Needs: []string{"review-schema"}, Files: []string{"supabase/migrations/20261229063137_catalog_storage.sql"}, Criteria: ids(6, 7, 9, 10, 11, 12)},
		{ID: "review-host", Needs: []string{"review-storage"}, Files: []string{"go.mod", "vercel.json", "main.go", "internal/cataloghost/host.go", "internal/catalogkit/service.go"}, Criteria: ids(1, 8, 9, 10, 13, 14, 15, 16, 17, 18)},
		{ID: "generate-handler", Needs: []string{"review-host"}, Files: []string{"catalog.go"}, Criteria: ids(1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 14)},
		{ID: "generate-client", Needs: []string{"generate-handler"}, Files: []string{"public/index.html", "public/app.js", "public/theme.css"}, Criteria: ids(2, 3, 4, 5, 6, 7, 11, 13, 16, 17, 18)},
	}
	var expected []string
	for _, t := range work {
		expected = append(expected, t.Files...)
	}
	if len(expected) != len(paths) {
		return nil, domain.ErrDenied
	}
	supplied := slices.Clone(paths)
	slices.Sort(expected)
	slices.Sort(supplied)
	if !slices.Equal(expected, supplied) {
		return nil, domain.ErrDenied
	}
	return work, nil
}

// Compile serializes only a planned review. pin is the digest of the caller's
// separately checked request, including the policy and budget.
func Compile(base, pin string, paths []string, raw []byte) (artifacts.Bundle, error) {
	t := item()
	if !domain.SHA(base) || !domain.Digest(pin) || t.Validate() != nil || domain.Hash(Ticket()) != TicketHash {
		return nil, domain.ErrInvalid
	}
	words, err := narrative(raw)
	if err != nil {
		return nil, err
	}
	work, err := tasks(paths)
	if err != nil {
		return nil, err
	}
	d := phase.Design{
		Project: t.Project, Revision: t.Revision, Base: base, Requirement: t.Body,
		Outcome: words["Outcome"], Decision: words["Decision"], Alternatives: []string{words["Alternative"]},
		Risk: "medium", Runtime: "go", Artifact: "vercel_prebuilt", Build: "go", Target: "vercel", Staging: "catalog-preview", Data: "supabase",
		Migration:      "manual",
		MigrationCheck: "Review the versioned additive SQL separately. Check owner RLS for rows and objects with two disposable principals and anonymous denial.",
		ForwardFix:     "Stop promotion on schema or access errors. Require a reviewed additive correction and repeat isolation checks.",
		Security:       "Keep the Vercel preview protected. Validate user identity and derive ownership in Go. Scope PostgREST and private Storage operations to that caller. Use bounded JSON errors without upstream bodies.",
		Availability:   "Retain data through refresh and redeploy. Reconcile unknown write outcomes before retrying.",
		Rollout:        "Require PILOT-42 evidence, design and migration approval, exact SHA and CI checks, immutable bundle, dedicated target allowlist and confirmed free capacity. Record deployment ID, URL, READY and dated independent checks.",
		Rollback:       "Require explicit approval and an earlier verified release mapping for the same isolated target. Retain data and recheck access, rows and files.",
		NonGoals:       []string{"No agent edits to trusted infrastructure. Generate only catalog.go, public/index.html, public/app.js and public/theme.css.", "No anonymous catalog access, service-role clients, telemetry or third-party scripts.", "No automatic migrations, paid resources or production promotion."},
		Interfaces:     interfaces(), Criteria: criteria(), Tasks: work, Budget: budget(), Review: review(words["Summary"]),
	}
	policy := phase.Policy{Project: d.Project, Base: base, Target: d.Target, Budget: d.Budget, AllowedFiles: paths}
	for _, c := range d.Criteria {
		policy.AllowedChecks = append(policy.AllowedChecks, c.Check)
	}
	plan, err := d.Compile(policy)
	if err != nil {
		return nil, err
	}
	if !plan.Delivery.Assessment.Review {
		return nil, domain.ErrDenied
	}
	scope := design.Scope{Workspace: "portable", Project: t.Project, Ticket: t.External, Revision: t.Revision, Input: TicketHash, Policy: pin}
	out := artifacts.Bundle{}
	if _, err = plan.WriteReview(out, scope); err != nil {
		return nil, err
	}
	if _, err = phase.VerifyReview(out, policy, scope); err != nil {
		return nil, err
	}
	return out, nil
}
