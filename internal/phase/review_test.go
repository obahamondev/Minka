package phase

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/design"
	"github.com/obahamondev/Minka/internal/domain"
)

func reviewExample(t *testing.T) (Design, Policy, design.Scope) {
	t.Helper()
	var d Design
	var p Policy
	var i domain.Item
	for name, dst := range map[string]any{"design": &d, "policy": &p, "ticket": &i} {
		b, e := os.ReadFile("../../testdata/catalog-" + name + ".json")
		if e != nil || domain.Strict(b, dst) != nil {
			t.Fatal(name, e)
		}
	}
	return d, p, design.Scope{Workspace: "example", Project: i.Project, Ticket: i.Native, Revision: i.Revision, Input: domain.Key(i), Policy: domain.Key(p)}
}
func renderExample(t *testing.T, d Design, p Policy, s design.Scope) (Plan, artifacts.Bundle, design.Manifest) {
	t.Helper()
	plan, e := d.Compile(p)
	if e != nil {
		t.Fatal(e)
	}
	b := artifacts.Bundle{}
	man, e := plan.WriteReview(b, s)
	if e != nil {
		t.Fatal(e)
	}
	return plan, b, man
}

func TestDesignPackage(t *testing.T) {
	d, p, s := reviewExample(t)
	plan, b, m := renderExample(t, d, p, s)
	if len(m.Files) != 10 || len(m.Icons) != 1 || m.Icons[0].Technology != "html5" || m.Icons[0].License != "CC BY 3.0" || m.Status != "planned" || !plan.Delivery.Assessment.Review || m.Source != domain.Hash(b["architecture.json"]) || m.Digest() != domain.Hash(b[design.Index]) {
		t.Fatal("manifest")
	}
	if again, e := VerifyReview(b, p, s); e != nil || again.Subject() != m.Subject() {
		t.Fatal("recompile", e)
	}
	for name, need := range map[string][]string{
		"spec.md": {"AC-03", "Rollback", s.Ticket, m.Source, "expand.sql"}, "functional.md": {"Catalog reader", "AC-01", m.Source},
		"architecture.svg": {"HTML5 Logo Badge", "GET /catalog/{id}", "database", "supabase", "→", m.Source},
		"data-model.svg":   {"catalog.id", "N:1", "PK", "FK", "internal", m.Source},
		"review.es.html":   {"Resumen funcional", "Arquitectura", "Modelo de datos", "Spec técnico", "Ampliar diagrama", "Sin evidencia"},
		"review.html":      {"Functional overview", "Data model", "Technical spec", "tabindex", "default-src 'none'", "node-lookup", "edge-request"},
	} {
		for _, s := range need {
			if !strings.Contains(strings.ToLower(string(b[name])), strings.ToLower(s)) {
				t.Fatalf("%s lacks %q", name, s)
			}
		}
		for _, s := range []string{"<script", "<iframe", "<foreignObject", "<image ", "javascript:", "href=\"http", "src=\"http", "%!", "onclick="} {
			if bytes.Contains(b[name], []byte(s)) {
				t.Fatalf("unsafe or unformatted %s", name)
			}
		}
		if strings.HasSuffix(name, ".svg") {
			dec := xml.NewDecoder(bytes.NewReader(b[name]))
			for {
				_, e := dec.Token()
				if e == io.EOF {
					break
				}
				if e != nil {
					t.Fatal(e)
				}
			}
		}
	}
	for name := range m.Files {
		prior := b[name]
		delete(b, name)
		if _, e := design.Verify(b, s, m.Digest()); e == nil {
			t.Fatal("accepted missing", name)
		}
		b[name] = append(bytes.Clone(prior), ' ')
		if _, e := design.Verify(b, s, m.Digest()); e == nil {
			t.Fatal("accepted modified", name)
		}
		b[name] = prior
	}
	stale := s
	stale.Workspace = "other"
	if _, e := VerifyReview(b, p, stale); e == nil {
		t.Fatal("cross-tenant replay")
	}
	stale = s
	stale.Revision = "r2"
	if _, e := VerifyReview(b, p, stale); e == nil {
		t.Fatal("stale revision")
	}
}

func TestDesignRejects(t *testing.T) {
	for name, alter := range map[string]func(*Design){
		"missing":           func(d *Design) { d.Review = design.Model{} },
		"dangling":          func(d *Design) { d.Review.Architecture.Edges[0].To = "missing" },
		"ambiguous":         func(d *Design) { d.Review.Architecture.Nodes[1].ID = "READER" },
		"endpoint":          func(d *Design) { d.Review.Architecture.Edges[0].Endpoint = "GET /secrets" },
		"auto-verified":     func(d *Design) { d.Review.Architecture.Nodes[0].Status = "deployed" },
		"missing data":      func(d *Design) { d.Review.Stores = nil },
		"unknown field":     func(d *Design) { d.Review.Stores[0].Entities[1].Fields[1].References = "catalog.missing" },
		"missing PK":        func(d *Design) { d.Review.Stores[0].Entities[0].Fields[0].Primary = false },
		"invalid actor":     func(d *Design) { d.Review.Overview.Journeys[0].Actor = "unlisted" },
		"unbound criterion": func(d *Design) { d.Review.Overview.Journeys[0].Requirements = []string{"AC-01"} },
		"script":            func(d *Design) { d.Review.Architecture.Edges[0].Purpose = "<script>run()</script>" },
		"address":           func(d *Design) { d.Review.Overview.Summary = "reader@example.invalid" },
		"remote image":      func(d *Design) { d.Decision = "![untrusted](https://example.invalid/logo)" },
		"question": func(d *Design) {
			d.Review.Questions = []design.Question{{ID: "owner", Prompt: "Who can view the item?", Mandatory: true}}
		},
	} {
		d, p, s := reviewExample(t)
		alter(&d)
		v, e := d.Compile(p)
		b := artifacts.Bundle{}
		if e == nil {
			_, e = v.WriteReview(b, s)
		}
		if e == nil || len(b) != 0 {
			t.Fatal("partial or accepted", name)
		}
		if name == "question" && !errors.Is(e, domain.ErrWait) {
			t.Fatal(e)
		}
	}
}

func TestDirectedReviewDiff(t *testing.T) {
	d, p, s := reviewExample(t)
	before, _, m := renderExample(t, d, p, s)
	next, _, r := reviewExample(t)
	next.Revision = "r2"
	r.Revision = next.Revision
	r.Input = domain.Key("changed ticket")
	next.Decision = "Notify a consumer about a completed lookup."
	next.Review.Overview.Journeys[0].Output = "A result followed by a callback"
	next.Review.Stores[0].Entities[0].Retention = "Expire after approved review"
	next.Review.Architecture.Nodes[1].Purpose = "Send a completion event"
	next.Interfaces = append(next.Interfaces, "POST /complete")
	ids := []string{"AC-01"}
	g := &next.Review.Architecture
	for _, kind := range []string{"queue", "worker"} {
		g.Nodes = append(g.Nodes, design.Node{ID: kind, Kind: kind, Tech: "unknown", Label: kind, Purpose: "Process a notification", Status: "unknown", Boundary: "Integration", Requirements: ids, Sources: []string{"decision"}})
	}
	g.Edges = append(g.Edges,
		design.Edge{ID: "publish", From: "lookup", To: "queue", Kind: "enqueue", Protocol: "AMQP", Purpose: "Publish notification", Requirements: ids},
		design.Edge{ID: "receive", From: "queue", To: "worker", Kind: "consume", Protocol: "AMQP", Purpose: "Consume notification", Requirements: ids},
		design.Edge{ID: "report", From: "worker", To: "lookup", Kind: "webhook", Protocol: "HTTPS", Endpoint: "POST /complete", Purpose: "Confirm delivery", Requirements: ids})
	after, b, m2 := renderExample(t, next, p, r)
	for _, x := range []string{"WEBHOOK", "ENQUEUE", "CONSUME", "POST /complete"} {
		if !strings.Contains(string(b["architecture.svg"]), x) {
			t.Fatal(x)
		}
	}
	diff, e := design.Diff(m, m2, d.Review, next.Review, before.Sections(), after.Sections())
	if e != nil || m.Subject() == m2.Subject() {
		t.Fatal("stale subject", e)
	}
	for _, kind := range []string{"technical", "node", "edge", "data_store", "journey"} {
		if !slices.ContainsFunc(diff.Changes, func(z design.Change) bool { return z.Kind == kind }) {
			t.Fatal("missing", kind)
		}
	}
	m2.Scope.Ticket = "another"
	if _, e = design.Diff(m, m2, d.Review, next.Review, before.Sections(), after.Sections()); e == nil {
		t.Fatal("cross-ticket comparison")
	}
}
