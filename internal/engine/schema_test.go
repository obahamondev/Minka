package engine

import (
	"context"
	"errors"
	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/phase"
	"github.com/obahamondev/Minka/internal/store"
	"os"
	"strings"
	"testing"
	"time"
)

func TestSchemaApproval(t *testing.T) {
	src, e := os.ReadFile("../../testdata/catalog-design.json")
	var design phase.Design
	if e != nil || domain.Strict(src, &design) != nil {
		t.Fatal("design", e)
	}
	run := &store.Run{ID: domain.Key("run"), Profile: store.Profile{Base: design.Base, Policy: domain.Key("policy"), Target: design.Target}, Item: domain.Item{Project: design.Project, Revision: design.Revision}, Records: map[string]store.Record{"spec": {Output: domain.Key("spec")}, "spec_gate": {Output: domain.Key("gate")}}}
	c := CandidateEvidence{Base: design.Base, Head: strings.Repeat("c", 40), Files: map[string]string{"migrations/expand.sql": domain.Key("expansion")}}
	s := &Step{Lease: store.Lease{Input: domain.Key("input"), Run: run}, Inputs: Inputs{"spec": {"architecture.json": src}, "implement": artifacts.Bundle{}}}
	if e = s.Inputs["implement"].JSON("candidate.json", c); e != nil {
		t.Fatal(e)
	}
	s.Node.ID = "staging"
	var p deliveryPlans
	p.target.Artifact.Digest = domain.Key("next")
	p.target.Artifact.Source = strings.Repeat("a", 40)
	p.target.Release = domain.Key("release")
	p.target.Profile.Environment = "staging"
	p.target.Profile.DestinationHash = domain.Key("stage")
	p.target.Profile.EvidenceAgeSeconds = 120
	var d Delivery
	ctx := t.Context()
	if _, e = d.reviewSchema(ctx, s, p); !errors.Is(e, domain.ErrDenied) {
		t.Fatal("missing reviewer", e)
	}
	intent, e := s.schemaIntent(p)
	if e != nil || intent == nil {
		t.Fatal(e)
	}
	now := time.Now().Unix()
	good := SchemaEvidence{Subject: intent.Subject(), Decision: domain.Key("decision"), Schema: domain.Key("schema"), PriorDigest: domain.Key("old"), Results: domain.Key("tests"), CurrentReader: true, TargetReader: true, ApplicationOnly: true, Checked: now - 1, Expires: now + 60}
	permit := good
	d.VerifySchema = func(context.Context, store.Lease, SchemaIntent) (SchemaEvidence, error) { return permit, nil }
	if _, e = d.reviewSchema(ctx, s, p); e != nil {
		t.Fatal(e)
	}
	for _, edit := range []func(*SchemaEvidence){
		func(v *SchemaEvidence) { v.TargetReader = false }, func(v *SchemaEvidence) { v.CurrentReader = false }, func(v *SchemaEvidence) { v.ApplicationOnly = false }, func(v *SchemaEvidence) { v.Schema = "" }, func(v *SchemaEvidence) { v.Results = "" }, func(v *SchemaEvidence) { v.Checked = now - 180 }, func(v *SchemaEvidence) { v.Expires = now }, func(v *SchemaEvidence) { v.PriorDigest = p.target.Artifact.Digest },
	} {
		permit = good
		edit(&permit)
		if _, e = d.reviewSchema(ctx, s, p); e == nil {
			t.Fatal("invalid evidence")
		}
	}
	permit = good
	s.Node.ID = "production"
	p.target.Profile.Environment = "production"
	p.target.Profile.DestinationHash = domain.Key("prod")
	if _, e = d.reviewSchema(ctx, s, p); e == nil {
		t.Fatal("staging approval reused")
	}
	s.Node.ID = "rollback"
	p.target.Profile.SchemaCompatible = true
	p.current = p.target
	p.target.Artifact.Digest = domain.Key("known-good")
	intent, e = s.schemaIntent(p)
	if e != nil {
		t.Fatal(e)
	}
	permit.Subject = intent.Subject()
	if _, e = d.reviewSchema(ctx, s, p); e == nil {
		t.Fatal("wrong failing release")
	}
	permit.PriorDigest = p.current.Artifact.Digest
	if _, e = d.reviewSchema(ctx, s, p); e != nil {
		t.Fatal(e)
	}
	design.Migration, design.MigrationCheck, design.ForwardFix = "none", "", ""
	if e = s.Inputs["spec"].JSON("architecture.json", design); e != nil {
		t.Fatal(e)
	}
	if _, e = d.reviewSchema(ctx, s, p); e == nil {
		t.Fatal("undeclared migration")
	}
}
