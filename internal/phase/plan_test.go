package phase

import (
	"errors"
	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/domain"
	"os"
	"testing"
)

func TestCheckedArchitecture(t *testing.T) {
	var d Design
	var p Policy
	for name, val := range map[string]any{"catalog-design": &d, "catalog-policy": &p} {
		b, e := os.ReadFile("../../testdata/" + name + ".json")
		if e != nil || domain.Strict(b, val) != nil {
			t.Fatal(name, e)
		}
	}
	p.LowRiskAuto = true
	d.Risk = "low"
	d.CostMicros = new(int64)
	v, e := d.Compile(p)
	b := artifacts.Bundle{}
	if e != nil || !v.Delivery.Assessment.Review || v.Delivery.OrderedTasks[0].ID != "expand" || v.Delivery.Checks["AC-02"] != "lookup-missing" || v.Write(b) != nil || len(b) != 4 {
		t.Fatal(v, e)
	}
	d.Tasks[0].Needs = []string{"expand", "expand"}
	if _, e = d.Compile(p); e == nil {
		t.Fatal("duplicate task edge")
	}
	d.Tasks[0].Needs = []string{"expand"}
	d.Criteria[1] = d.Criteria[0]
	d.Criteria[1].ID = "AC-02"
	d.Criteria[1].Expected = "HTTP 404"
	if _, e = d.Compile(p); !errors.Is(e, domain.ErrConflict) {
		t.Fatal("contradictory criteria", e)
	}
	d.Criteria[1].Input = "GET /catalog/not-found"
	d.Interfaces = []string{"   "}
	if _, e = d.Compile(p); e == nil {
		t.Fatal("empty interface")
	}
}
func TestAmbiguousRoute(t *testing.T) {
	tri := Triage{Route: "duplicate", Duplicate: "ticket-1", Scope: []string{"route"}, Evidence: []string{"issue"}, Risk: "low", Estimate: "small", Type: "bug", Priority: "P0"}
	i := domain.Item{Ref: domain.Ref{Native: "ticket-1"}, Title: "a", Body: "b", State: "ready", Dispatchable: true, DependenciesKnown: true}
	if _, e := tri.RouteFor(i); e == nil {
		t.Fatal("self duplicate")
	}
	tri.Route = "implement"
	if tri.Validate() == nil {
		t.Fatal("two routes")
	}
	tri.Duplicate = ""
	tri.Questions = []string{"Which HTTP code?"}
	if r, e := tri.RouteFor(i); e != nil || r != "needs_input" {
		t.Fatal("unanswered question", e)
	}
	for _, name := range []string{"a/.codex/config.toml", ".ssh/id_rsa", "a/.aws/config", "foo\tbar", "tls.key", "a/.gitconfig"} {
		if SafePath(name) {
			t.Fatal(name)
		}
	}
}
