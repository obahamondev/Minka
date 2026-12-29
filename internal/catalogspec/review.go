package catalogspec

import (
	"strings"

	"github.com/obahamondev/Minka/internal/design"
)

func node(id, kind, tech, label, purpose, boundary string, requirements []string) design.Node {
	return design.Node{ID: id, Kind: kind, Tech: tech, Label: label, Purpose: purpose, Boundary: boundary, Status: "planned",
		Requirements: requirements, Sources: []string{"requirement", "policy"}}
}

func architecture() design.Graph {
	readWrite := ids(2, 3, 4, 5, 9, 10, 11, 12)
	files := ids(6, 7, 9, 10, 11, 12)
	account := ids(9, 10, 16, 17, 18)
	all := ids(1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18)
	g := design.Graph{Nodes: []design.Node{
		node("web", "client", "html5", "Catalog web client", "Work with owned items and one text file per item.", "Browser", ids(2, 3, 4, 5, 6, 7, 11, 13, 16, 17, 18)),
		node("host", "gateway", "vercel", "Vercel preview", "Serve static assets and route same-origin requests.", "Protected preview", all),
		node("api", "api", "go", "Go HTTP API", "Validate requests and enforce ownership using net/http.", "Protected preview", all),
		node("auth", "identity", "supabase", "Supabase Auth", "Validate the caller and issue scoped user sessions.", "Dedicated Supabase project", account),
		node("rest", "integration", "postgrest", "PostgREST", "Apply the caller's authorization to catalog operations.", "Dedicated Supabase project", readWrite),
		node("db", "database", "postgresql", "Supabase PostgreSQL", "Isolate catalog rows by authenticated owner.", "Dedicated Supabase project", readWrite),
		node("storage", "storage", "supabase", "Private Supabase Storage", "Protect catalog-files objects using per-owner policies.", "Dedicated Supabase project", files),
	}}
	link := func(id, from, to, kind, protocol, purpose, security string, required []string) {
		g.Edges = append(g.Edges, design.Edge{ID: id, From: from, To: to, Kind: kind, Protocol: protocol, Purpose: purpose,
			Security: security, Retry: "Reconcile uncertain outcomes before retrying.", Requirements: required})
	}
	link("browser", "web", "host", "integration", "HTTPS", "Open the protected catalog and use same-origin routes.", "Private session cookie. No service credentials.", ids(13, 16, 17, 18))
	for i, c := range checks() {
		if c.route == "" {
			continue
		}
		security := "Check the private session or bearer via Supabase Auth."
		switch c.route {
		case "GET /ready", "GET /login":
			security = "Protected preview only. Omit private data."
		case "POST /api/session":
			security = "Validate a disposable principal. Disable sign-up."
		}
		retry := "Bound read retries."
		if !strings.HasPrefix(c.route, "GET ") {
			retry = "Reconcile before repeating a write."
		}
		g.Edges = append(g.Edges, design.Edge{ID: "route-" + c.name, From: "host", To: "api", Kind: "api", Protocol: "HTTPS", Endpoint: c.route,
			Purpose: c.expected, Security: security, Retry: retry, Requirements: ids(i + 1)})
	}
	link("identity", "api", "auth", "authenticate", "HTTPS", "Verify the caller and derive the principal UUID.", "No client-supplied owner or service-role access.", account)
	link("records", "api", "rest", "integration", "HTTPS", "List or modify user-owned catalog rows.", "Forward only the caller's authorization.", readWrite)
	link("lookup", "rest", "db", "read", "SQL", "Read visible rows and check item ownership before file access.", "Restrict reads to auth.uid() equal to owner_id.", ids(2, 4, 6, 7, 9, 10))
	link("persist", "rest", "db", "write", "SQL", "Create or update an owned item.", "Enforce owner_id with RLS on both old and new rows.", ids(3, 5, 9, 10, 12))
	link("upload", "api", "storage", "write", "HTTPS", "Store one bounded text object at owner/item/file.txt.", "Use a user-scoped token and enforce item ownership in Storage policies.", ids(6, 9, 10, 12))
	link("download", "api", "storage", "read", "HTTPS", "Return the exact original bytes to the owner.", "Use a user-scoped token. Deny public object reads.", ids(7, 9, 10, 11))
	return g
}

func stores() []design.Store {
	// Entity IDs are local symbols. Name and constraint retain the exact
	// qualified PostgreSQL identifiers. Object path parts are logical links.
	users := design.Entity{ID: "auth_users", Name: "auth.users", Purpose: "Reference the Supabase-managed identity without a new user table.",
		Retention: "Use the dedicated project's disposable account lifecycle.", Requirements: ids(3, 9, 10, 12, 17),
		Fields: []design.Field{{ID: "id", Type: "uuid", Primary: true, Classification: "restricted", Constraint: "Supabase Auth principal UUID"}}}
	rows := design.Entity{ID: "catalog_items", Name: "public.catalog_items", Purpose: "Keep a synthetic item and its immutable authenticated owner.",
		Retention: "Retain items across refresh and redeploy until authorized cleanup.", Requirements: ids(2, 3, 4, 5, 9, 10, 11, 12),
		Fields: []design.Field{
			{ID: "id", Type: "uuid", Primary: true, Classification: "internal", Constraint: "Generate a stable UUID for each item."},
			{ID: "owner_id", Type: "uuid", References: "auth_users.id", Cardinality: "N:1", Classification: "restricted", Constraint: "FK auth.users.id. Require auth.uid() for reads and writes."},
			{ID: "name", Type: "text", Classification: "confidential", Constraint: "Require 1 to 100 characters."},
			{ID: "description", Type: "text", Classification: "confidential", Constraint: "Require 1 to 1000 characters."},
			{ID: "created_at", Type: "timestamptz", Classification: "internal", Constraint: "Set on creation."},
			{ID: "updated_at", Type: "timestamptz", Classification: "internal", Constraint: "Track the latest update."},
		}}
	objects := design.Entity{ID: "catalog_files", Name: "catalog-files", Purpose: "Keep one private text object per item. Owner and item references are path components.",
		Retention: "Preserve files across refresh and redeploy until authorized cleanup.", Requirements: ids(6, 7, 9, 10, 11, 12),
		Fields: []design.Field{
			{ID: "path", Type: "text", Primary: true, Classification: "confidential", Constraint: "Private bucket key owner/item/file.txt derived by the API."},
			{ID: "owner", Type: "uuid", References: "auth_users.id", Cardinality: "N:1", Classification: "restricted", Constraint: "First path segment matches the authenticated owner."},
			{ID: "item", Type: "uuid", Unique: true, References: "catalog_items.id", Cardinality: "0..1:1", Classification: "internal", Constraint: "Second segment identifies a catalog item owned by that user."},
			{ID: "content", Type: "bytes", Classification: "confidential", Constraint: "Require 1 to 65536 UTF-8 bytes of synthetic text/plain."},
		}}
	return []design.Store{{Node: "db", Tech: "postgresql", Entities: []design.Entity{users, rows}}, {Node: "storage", Tech: "supabase", Entities: []design.Entity{objects}}}
}

func review(summary string) design.Model {
	const owner = "Signed-in catalog owner"
	const tester = "Access reviewer"
	const operator = "Release reviewer"
	return design.Model{Schema: design.Schema, Architecture: architecture(), Stores: stores(), Questions: []design.Question{},
		Overview: design.Overview{Summary: summary, Actors: []string{owner, tester, operator}, Journeys: []design.Journey{
			{ID: "session", Actor: owner, Capability: "Sign in and end the private session.", Input: "Disposable test identity", Output: "Scoped access with explicit logout", Requirements: ids(16, 17, 18), Nodes: []string{"web", "host", "api", "auth"}},
			{ID: "edit", Actor: owner, Capability: "List, open, create and update personal items.", Input: "JSON name and description", Output: "Validated item visible only to its owner", Requirements: ids(2, 3, 4, 5, 13), Nodes: []string{"web", "host", "api", "auth", "rest", "db"}},
			{ID: "attachment", Actor: owner, Capability: "Attach and retrieve one private text file.", Input: "Owned item and multipart field file", Output: "Original bytes after refresh and redeploy", Requirements: ids(6, 7, 11), Nodes: []string{"web", "api", "rest", "db", "storage"}},
			{ID: "isolation", Actor: tester, Capability: "Check invalid requests and owner isolation.", Input: "Invalid bodies, anonymous requests and a second principal", Output: "Bounded errors without private records or upstream details", Requirements: ids(8, 9, 10), Nodes: []string{"api", "auth", "rest", "db", "storage"}},
			{ID: "release", Actor: operator, Capability: "Review migration, immutable CI evidence and preview readiness.", Input: "Candidate mapping and protected preview", Output: "Independent checks for the exact candidate and approved target", Requirements: ids(1, 12, 14, 15), Nodes: []string{"host", "api", "db", "storage"}},
		}}}
}
