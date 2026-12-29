package catalogspec

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/obahamondev/Minka/internal/design"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/phase"
)

const example = `{"Summary":"An owner keeps a catalog and one text attachment per item.","Outcome":"An owner can read the updated item after a refresh.","Decision":"Place the Go HTTP API beside the client to simplify session checks.","Alternative":"A separate API host would require cross-origin access controls."}`

func files() []string {
	return []string{"go.mod", "vercel.json", "main.go", "internal/cataloghost/host.go", "internal/catalogkit/service.go",
		"supabase/migrations/20261229063118_catalog_items.sql", "supabase/migrations/20261229063137_catalog_storage.sql",
		"catalog.go", "public/index.html", "public/app.js", "public/theme.css"}
}

func TestPinnedCatalogReview(t *testing.T) {
	raw := Ticket()
	var ticket domain.Item
	if domain.Strict(raw, &ticket) != nil || ticket.Validate() != nil || ticket.Dispatchable || ticket.Disposition() == "ready" ||
		domain.Hash(raw) != TicketHash || len(ticket.BlockedBy) != 1 || ticket.BlockedBy[0].Native != "PILOT-42" {
		t.Fatal("ticket is invalid or grants admission")
	}
	raw[0] = '!'
	if domain.Hash(Ticket()) != TicketHash {
		t.Fatal("mutable ticket bytes")
	}
	base, pin := strings.Repeat("a", 40), domain.Key("request", budget(), files())
	scope := design.Scope{Workspace: "portable", Project: "catalog", Ticket: "CAT-18", Revision: "v1", Input: TicketHash, Policy: pin}
	bundle, err := Compile(base, pin, files(), []byte(example))
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := design.Verify(bundle, scope, domain.Hash(bundle[design.Index]))
	if err != nil || manifest.Status != "planned" || len(bundle) != 11 {
		t.Fatal("incorrect review binding", err)
	}
	t.Logf("ticket=%s files=%d", TicketHash, len(bundle))
	var d phase.Design
	var delivery phase.DeliveryPlan
	if bundle.Decode("architecture.json", &d) != nil || bundle.Decode("delivery-plan.json", &delivery) != nil ||
		d.CheckReview() != nil || !delivery.Assessment.Review || d.Base != base || d.Target != "vercel" || d.Data != "supabase" ||
		d.Production != "" || d.Migration != "manual" || d.Destructive || d.Budget.Spend != 0 || d.Budget.Turns != 2 ||
		d.Budget.Tokens == nil || *d.Budget.Tokens != 30000 || d.CostMicros != nil || len(d.Criteria) != 18 {
		t.Fatal("unsafe plan")
	}
	want := []string{"GET /ready", "GET /api/catalog", "POST /api/catalog", "GET /api/catalog/{id}", "PATCH /api/catalog/{id}",
		"POST /api/catalog/{id}/file", "GET /api/catalog/{id}/file", "GET /login", "POST /api/session", "POST /api/logout"}
	var endpoints, generated []string
	for _, edge := range d.Review.Architecture.Edges {
		if edge.Kind == "api" {
			endpoints = append(endpoints, edge.Endpoint)
		}
	}
	for _, task := range delivery.OrderedTasks {
		if strings.HasPrefix(task.ID, "generate-") {
			generated = append(generated, task.Files...)
		}
	}
	if !slices.Equal(want, d.Interfaces) || !slices.Equal(want, endpoints) || !slices.Equal(generated, files()[7:]) {
		t.Fatal("altered routes or agent paths")
	}
	for _, value := range []string{"public.catalog_items", "auth.users.id", "owner_id", "created_at", "updated_at", "catalog-files", "owner/item/file.txt", "catalog_items.id"} {
		if !bytes.Contains(bundle["data-model.md"], []byte(value)) {
			t.Fatal("missing relationship", value)
		}
	}
	scope.Policy = domain.Key("different-policy")
	if _, err = design.Verify(bundle, scope, manifest.Digest()); err == nil {
		t.Fatal("stale policy accepted")
	}
}

func TestClosedCatalogInput(t *testing.T) {
	var schema struct {
		Type       string   `json:"type"`
		Required   []string `json:"required"`
		Properties map[string]struct {
			Type string `json:"type"`
			Max  int    `json:"maxLength"`
		} `json:"properties"`
		Extra *bool `json:"additionalProperties"`
	}
	if json.Unmarshal(Schema(), &schema) != nil || schema.Type != "object" || len(schema.Required) != 4 || len(schema.Properties) != 4 || schema.Extra == nil || *schema.Extra {
		t.Fatal("open schema")
	}
	for _, name := range schema.Required {
		if p := schema.Properties[name]; p.Type != "string" || p.Max != 140 || !strings.Contains(Prompt, name) {
			t.Fatal(name)
		}
	}
	base, pin := strings.Repeat("b", 40), domain.Key("policy")
	reject := func(sha, policy string, paths []string, raw string) {
		t.Helper()
		if out, e := Compile(sha, policy, paths, []byte(raw)); e == nil || out != nil {
			t.Fatal("unapproved contract accepted")
		}
	}
	reject("main", pin, files(), example)
	reject(base, "invalid", files(), example)
	reject(base, pin, files()[1:], example)
	for _, path := range []string{"../main.go", ".env", "public/app.js", "supabase/migrations/other.sql"} {
		paths := files()
		paths[5] = path
		reject(base, pin, paths, example)
	}
	for _, bad := range []string{
		strings.Replace(example, "Summary", "summary", 1),
		strings.Replace(example, "{", `{"Summary":"override",`, 1),
		strings.Replace(example, "{", `{"Budget":{"Spend":1},`, 1),
		strings.Replace(example, "An owner", "<script>", 1),
		strings.Replace(example, "An owner", strings.Repeat("x", 141), 1),
		strings.Replace(example, "An owner", "A deployed service", 1),
	} {
		reject(base, pin, files(), bad)
	}
}
