package engine

import (
	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/design"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/phase"
	"github.com/obahamondev/Minka/internal/store"
	"os"
	"testing"
)

func TestDevelopmentRequiresManifest(t *testing.T) {
	p := AgentPolicy{Workspace: "tenant-a"}
	var d phase.Design
	r := &store.Run{Records: map[string]store.Record{"spec": {State: "succeeded", Output: domain.Key("outer")}}}
	for name, out := range map[string]any{"design": &d, "policy": &p.Project, "ticket": &r.Item} {
		raw, e := os.ReadFile("../../testdata/catalog-" + name + ".json")
		if e != nil || domain.Strict(raw, out) != nil {
			t.Fatal(e)
		}
	}
	r.Profile = store.Profile{Policy: domain.Key(p), Build: d.Build, Target: d.Target, Base: d.Base}
	r.Workflow.Defaults.Budget = d.Budget
	plan, e := d.Compile(p.Project)
	if e != nil {
		t.Fatal(e)
	}
	b := artifacts.Bundle{}
	if _, e = plan.WriteReview(b, p.ReviewScope(r.Item)); e != nil {
		t.Fatal(e)
	}
	if p.CheckSpec(r, b, false) != nil || p.CheckSpec(r, b, true) == nil {
		t.Fatal("unreviewed answer admitted")
	}
	subject := domain.Key("test decision")
	r.Records["spec_gate"] = store.Record{State: "succeeded", Output: subject, Approval: &store.Wait{Subject: subject, Evidence: domain.Key("exact gate")}}
	if e = p.CheckSpec(r, b, true); e != nil {
		t.Fatal(e)
	}
	old := r.Item
	r.Item.Revision = "r2"
	if p.CheckSpec(r, b, true) == nil {
		t.Fatal("stale decision admitted")
	}
	r.Item = old
	delete(b, design.Index)
	if p.CheckSpec(r, b, true) == nil || p.CheckSpec(r, b, false) == nil {
		t.Fatal("legacy plan passed the new gate")
	}
}
