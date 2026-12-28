package phase

import (
	"github.com/obahamondev/Minka/internal/domain"
	"testing"
)

func TestGate(t *testing.T) {
	p := 0
	i := domain.Item{Title: "x", Body: "x", State: "ready", Dispatchable: true, DependenciesKnown: true, Priority: &p}
	tri := Triage{Route: "implement", Type: "bug", Priority: "P3", Risk: "high", Estimate: "small", Evidence: []string{"ticket"}, Scope: []string{"x"}}
	if tri.EffectivePriority(i) != "P0" {
		t.Fatal("priority")
	}
	if route, e := tri.RouteFor(i); e != nil || route != "needs_input" {
		t.Fatal(route, e)
	}
	tri.Route = "split"
	tri.Children = []Child{{"a", "a", []string{"b"}}, {"b", "b", []string{"a"}}}
	if tri.Validate() == nil {
		t.Fatal("cycle")
	}
	for _, f := range []string{"../x", ".github/workflows/ci.yml", "/tmp/x", ".env", ".git/config", "a/../b"} {
		if SafePath(f) {
			t.Fatal(f)
		}
	}
}
