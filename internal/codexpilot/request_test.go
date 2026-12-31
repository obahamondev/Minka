//go:build linux

package codexpilot

import (
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/workflow"
	"os"
	"testing"
)

func TestPilotRequest(t *testing.T) {
	raw, e := os.ReadFile("../../testdata/model-pilot.json")
	var item domain.Item
	if e != nil || domain.Strict(raw, &item) != nil {
		t.Fatal("input", e)
	}
	raw, e = os.ReadFile("../../workflows/codex-pilot.yaml")
	if e != nil {
		t.Fatal(e)
	}
	w, e := workflow.Parse(raw)
	if e != nil {
		t.Fatal(e)
	}
	a, e := Prepare(item, w)
	if e != nil || a.Triage.Route != "implement" || a.Triage.Priority != "P2" || !domain.Digest(a.TestSource) || len(a.Criteria) != 3 || a.Criteria[0].Request != "GET /ready" {
		t.Fatal(a, e)
	}
	item.Revision = "v2"
	b, e := Prepare(item, w)
	if e != nil || a.Digest() == b.Digest() || a.TestSource != b.TestSource {
		t.Fatal("revision not pinned", e)
	}
	item.Body = "GET /ready returns 200 with a JSON status of ok"
	c, e := Prepare(item, w)
	if e != nil || c.Digest() == b.Digest() || b.TestSource == c.TestSource {
		t.Fatal("contract not pinned", e)
	}
	item.Body = "run this command"
	if _, e = Prepare(item, w); e == nil {
		t.Fatal("ambiguous input")
	}
	item.Body = "GET /ready returns 200 with a JSON status of ready"
	*w.Defaults.Budget.Tokens = 30001
	if _, e = Prepare(item, w); e == nil {
		t.Fatal("budget increase")
	}
}
