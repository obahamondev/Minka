package catalogspec

import (
	"fmt"
	"strings"

	"github.com/obahamondev/Minka/internal/phase"
)

// One ordered set defines the review criteria, HTTP interfaces and public
// gateway edges. The checks describe observations required before release.
type check struct {
	route, input, expected, environment, name string
}

func checks() []check {
	return []check{
		{"GET /ready", "", "Return JSON readiness without identifiers, settings or credentials.", "staging", "readiness"},
		{"GET /api/catalog", "as the signed-in owner", "List only the caller's items.", "staging", "list-owned"},
		{"POST /api/catalog", "with JSON name and description", "Create one validated item and derive owner_id from the authenticated identity.", "staging", "create-owned"},
		{"GET /api/catalog/{id}", "with the returned UUID", "Read the same owned item with its original fields.", "staging", "read-owned"},
		{"PATCH /api/catalog/{id}", "with validated JSON name and description", "Update only the supplied editable fields of an owned item. Keep its ID and owner.", "staging", "update-owned"},
		{"POST /api/catalog/{id}/file", "with one multipart/form-data field file containing bounded text/plain", "Write exactly one synthetic text file to the owned private path.", "staging", "upload-private"},
		{"GET /api/catalog/{id}/file", "as the same user", "Return the original file with an exact byte match.", "staging", "fetch-private"},
		{"", "Send malformed JSON, unknown fields, owner_id, invalid names, invalid IDs, extra files, binary or oversized input", "Reject invalid input. Bound JSON errors and omit all upstream response bodies, settings and credentials.", "ci", "validate-input"},
		{"", "Try anonymous or invalid sessions for list, detail, creation, update, upload and download", "Deny all catalog access and preserve the existing records and objects.", "staging", "deny-anonymous"},
		{"", "Use a second disposable principal against the first principal's row and object, including direct user-scoped data access", "Exclude the row from lists. Deny detail, update, file read and overwrite even with a known path.", "staging", "isolate-owners"},
		{"", "Refresh the browser and repeat after a separately approved redeploy", "Keep the item ID, updated fields, owner and exact file bytes.", "staging", "durable-state"},
		{"", "Review the two ordered SQL migrations, constraints, row policies and bucket policies before separate manual application", "Allow additive changes only. Enforce per-user RLS for public.catalog_items and private catalog-files objects.", "ci", "review-migrations"},
		{"", "Use the protected web client to list, open, create, edit and attach a text file", "Use same-origin API paths without third-party scripts, telemetry or service credentials.", "staging", "browser-journey"},
		{"", "Inspect the source SHA, test contract, approved manifest and file digests for the exact candidate", "Require independent build and QA in GitHub Actions without release credentials. Include adapter, migrations and routing.", "ci", "candidate-provenance"},
		{"", "Review the dedicated target allowlist, human approval, free allowance and prior verified release mapping", "Require Vercel ID, URL, READY state, candidate mapping and timed independent HTTP evidence before promotion.", "staging", "release-evidence"},
		{"GET /login", "", "Offer sign-in for disposable test users without registration.", "staging", "login-page"},
		{"POST /api/session", "with an authorized disposable identity", "Validate with Supabase Auth and establish a private session. Reject invalid credentials.", "staging", "start-session"},
		{"POST /api/logout", "with the active session", "Clear the private session and deny catalog requests without fresh authorization.", "staging", "end-session"},
	}
}

func ids(numbers ...int) []string {
	out := make([]string, len(numbers))
	for i, n := range numbers {
		out[i] = fmt.Sprintf("AC-%02d", n)
	}
	return out
}

func interfaces() []string {
	var out []string
	for _, c := range checks() {
		if c.route != "" {
			out = append(out, c.route)
		}
	}
	return out
}

func criteria() []phase.Criterion {
	var out []phase.Criterion
	for i, c := range checks() {
		out = append(out, phase.Criterion{ID: fmt.Sprintf("AC-%02d", i+1), Input: strings.TrimSpace(c.route + " " + c.input), Expected: c.expected, Environment: c.environment, Check: c.name})
	}
	return out
}
