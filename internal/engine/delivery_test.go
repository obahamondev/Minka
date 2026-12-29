package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/phase"
	"github.com/obahamondev/Minka/internal/release"
	"github.com/obahamondev/Minka/internal/store"
	"github.com/obahamondev/Minka/internal/tracker"
)

// These targets have no SDK or network access. The first write succeeds
// at the provider but the response is lost en route to the controller.
type recordedTarget struct {
	revisions map[string]string
	actions   []string
}

func (v *recordedTarget) Current(_ context.Context, b release.Binding) (string, error) {
	return v.revisions[b.Plan.Profile.Environment], nil
}
func (v *recordedTarget) Check(_ context.Context, b release.Binding) error {
	if !b.Valid() {
		return domain.ErrDenied
	}
	return nil
}
func (v *recordedTarget) Apply(_ context.Context, b release.Binding, key string, rollback bool) error {
	if !domain.Digest(key) || rollback != (b.Revision == "v1") {
		return domain.ErrDenied
	}
	v.revisions[b.Plan.Profile.Environment] = b.Revision
	v.actions = append(v.actions, b.Plan.Profile.Environment+"-"+b.Revision)
	if len(v.actions) == 1 {
		return domain.ErrUnknown
	}
	return nil
}

func TestDeliveryInspection(t *testing.T) {
	ctx := t.Context()
	c, base := setup(t, "green")
	r, e := c.State.Load(ctx, base)
	if e != nil {
		t.Fatal(e)
	}
	r.Item.Native = "801"
	r.Workflow.Mode = "production"
	r.Workflow.Defaults.Production.Enabled = true
	r.Workflow.Nodes[16].Enabled = nil
	r.Workflow.Nodes[17].Enabled = nil
	r.Profile.Target = "ecs-fargate"
	r.Profile.Build = "container"
	stage := release.Destination{Resource: "stage", ProbeURL: "https://staging.invalid/check"}
	prod := release.Destination{Resource: "prod", ProbeURL: "https://production.invalid/check"}
	zero := int64(0)
	profile := release.Profile{Project: r.Item.Project, Version: "v1", Target: r.Profile.Target, Environment: "staging", Policy: r.Profile.Policy, BuildProfile: domain.Key("builder"), Registry: "registry.invalid/sample", CostMicros: &zero, CapMicros: &zero, ObservationSeconds: 1, EvidenceAgeSeconds: 120, DestinationHash: domain.Key(stage), Required: []string{"final-checks"}}
	live := profile
	live.Environment = "production"
	live.Production = true
	live.DestinationHash = domain.Key(prod)
	live.PermitRollback = true
	live.SchemaCompatible = true
	conf := DeliveryPolicy{Stage: profile, Production: &live, Build: r.Profile.Build, Binding: "test:build", Scope: domain.Key("test:scope"), IssuerPolicy: domain.Key("test:issuer")}
	r.Profile.Version = conf.Version()
	a, e := c.State.Admit(ctx, r.Item, "test:delivery", r.Workflow, r.Profile)
	if e != nil {
		t.Fatal(e)
	}
	driver := &recordedTarget{revisions: map[string]string{"production": "v1"}}
	permitted := []string{}
	monitorReady := false
	broker := &release.Broker{Driver: driver, Production: true, Targets: map[string]release.Binding{},
		Permit: func(_ context.Context, purpose string, b release.Binding, key string) error {
			if !domain.Digest(key) || !b.Valid() {
				return domain.ErrDenied
			}
			permitted = append(permitted, purpose)
			return nil
		},
		Monitor: func(ctx context.Context, b release.Binding, r release.Receipt) (release.Observation, error) {
			if !monitorReady {
				return release.Observation{}, domain.ErrWait
			}
			// Observe a full minimum window against the same wall clock as SQLite.
			select {
			case <-ctx.Done():
				return release.Observation{}, ctx.Err()
			case <-time.After(time.Until(time.Unix(r.At+1, 0))):
			}
			return release.Observation{Subject: domain.Key(r), Proof: domain.Key("test", r), Start: r.At, End: r.At + 1, Healthy: true}, nil
		}}
	broker.Transport = checkTransport(func(req *http.Request) (*http.Response, error) {
		for _, b := range broker.Targets {
			env := b.Plan.Profile.Environment
			if b.Destination.ProbeURL == req.URL.String() && driver.revisions[env] == b.Revision {
				healthy := env != "production" || b.Revision == "v1"
				body := fmt.Sprintf(`{"source":%q,"digest":%q,"ready":true,"healthy":%t,"smoke":true}`, b.Plan.Artifact.Source, b.Plan.Artifact.Digest, healthy)
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
			}
		}
		return nil, domain.ErrDenied
	})
	sha := strings.Repeat("d", 40)
	start := time.Now().Unix()
	ready := false
	d := &Delivery{State: c.State, Objects: c.Objects, Config: conf, Broker: broker}
	c.Worker = d
	c.Refresh = func(context.Context, *store.Run) error { return nil }
	d.Next = stepFunc(func(ctx context.Context, s *Step) error {
		if s.Node.Kind == "agent" {
			s.Result.Tokens = &zero
		}
		switch s.Node.ID {
		case "spec":
			return s.Output.JSON("architecture.json", phase.Design{Project: r.Item.Project, Revision: r.Item.Revision, Base: r.Profile.Base, Target: r.Profile.Target, Data: "none", Migration: "none"})
		case "implement":
			return s.Output.JSON("candidate.json", CandidateEvidence{Base: r.Profile.Base, Head: strings.Repeat("b", 40), Files: map[string]string{"main.go": domain.Key("candidate")}})
		case "merge":
			s.Output["release.sha"] = []byte(sha)
			return s.Output.JSON("merge-proof.json", tracker.MergeProof{Base: s.Run.Profile.Base, Head: strings.Repeat("b", 40), Final: sha, Tree: strings.Repeat("c", 40), Gate: s.Run.Records["ci_merge_gate"].Output, Subject: domain.Key("observed"), Merged: start - 2})
		case "post_merge_ci":
			return s.Output.JSON("checks.json", []release.Check{{ID: "github:42", Source: sha, Status: "passed", Proof: domain.Key("ci"), At: start - 1}})
		}
		return s.Output.JSON("proof.json", s.Node.ID)
	})
	d.ReadBuild = func(_ context.Context, head, issuer string) (BuildResult, error) {
		if head != sha || issuer != conf.IssuerPolicy {
			return BuildResult{}, domain.ErrDenied
		}
		if !ready {
			return BuildResult{}, domain.ErrWait
		}
		out := BuildResult{Run: "test:42", SBOM: []byte("inventory"), Bundle: []byte("attested")}
		digest := domain.Key("image")
		desc := release.Descriptor{Type: "oci", Source: sha, Registry: profile.Registry + "@" + digest, Digest: digest, Profile: profile.BuildProfile, Run: out.Run, SBOM: domain.Hash(out.SBOM), Scan: "passed", Provenance: domain.Hash(out.Bundle), Required: []struct{ ID, SHA, Status string }{{"final-checks", sha, "passed"}}}
		out.Descriptor, _ = json.Marshal(desc)
		return out, nil
	}
	d.VerifyOCI = func(_ context.Context, desc release.Descriptor, raw []byte, issuer string) error {
		if issuer != conf.IssuerPolicy || string(raw) != "attested" || desc.Run != "test:42" {
			return domain.ErrDenied
		}
		return nil
	}
	var captured store.Lease
	d.Authorize = func(_ context.Context, l store.Lease, b release.Binding, subject string) (release.Grant, error) {
		captured = l
		p := b.Plan
		return release.Grant{Actor: "test:operator", Release: p.Release, Digest: p.Artifact.Digest, Profile: p.Profile.Hash(), Environment: p.Profile.Environment, Policy: p.Profile.Policy, Evidence: subject, Expires: time.Now().Unix() + 120}, nil
	}
	advance := func(until string) *store.Run {
		t.Helper()
		after, err := c.Advance(ctx, a.ID, false, until)
		if err != nil {
			t.Fatal(until, err, after.State, after.Active)
		}
		return after
	}
	approve := func(node string) {
		t.Helper()
		after := advance("")
		if after.State != "waiting" || after.Wait == nil || after.Wait.Node != node || after.Active != "" {
			t.Fatal(node, after.State, after.Reason, after.Wait)
		}
		if err := c.State.Decide(ctx, store.Decision{Run: a.ID, Subject: after.Wait.Subject, Actor: "test:reviewer", Delivery: node, Allow: true}); err != nil {
			t.Fatal(err)
		}
	}
	signal := func(after *store.Run, node, kind string) {
		t.Helper()
		w := after.Wait
		if w == nil || w.Node != node || w.Watch == nil || after.Active != "" || after.Usage.Turns != 5 {
			t.Fatal(after.State, after.Reason, w)
		}
		n, err := c.State.(*store.DB).Notify(ctx, store.Signal{Watch: *w.Watch, Kind: kind, Delivery: node, Digest: domain.Key(node)})
		if n != 1 || err != nil {
			t.Fatal(n, err)
		}
	}
	approve("spec_gate")
	approve("ci_merge_gate")
	signal(advance(""), "build", "checks")
	ready = true
	built := advance("build")
	input, err := c.Read(ctx, built)
	var image release.Artifact
	if err != nil || input["build"].Decode("release.json", &image) != nil {
		t.Fatal(err)
	}
	bind := func(a release.Artifact, p release.Profile, dest release.Destination, rev string) release.Binding {
		plan, err := release.NewPlan(a, p, a.Source)
		if err != nil {
			t.Fatal(err)
		}
		b := release.Binding{Plan: plan, Destination: dest, Revision: rev}
		broker.Targets[b.Key()] = b
		return b
	}
	bind(image, profile, stage, "v2")
	current := bind(image, live, prod, "v2")
	previous := image
	previous.Digest = domain.Key("old")
	previous.Source = strings.Repeat("a", 40)
	previous.RegistryRef = profile.Registry + "@" + previous.Digest
	previous.Checks = []release.Check{{ID: "final-checks", Source: previous.Source, Status: "passed", Proof: domain.Key("before"), At: start - 100}}
	old := bind(previous, live, prod, "v1")
	receipt, err := broker.Inspect(ctx, old.Key())
	if err != nil {
		t.Fatal(err)
	}
	receipt.At = start - 20
	good := release.Evidence{Receipt: receipt, LiveSource: receipt.Source, LiveDigest: receipt.Digest, Ready: true, Healthy: true, Smoke: true, Observed: start - 18, Monitor: &release.Observation{Subject: domain.Key(receipt), Proof: domain.Key("observed"), Start: start - 20, End: start - 18, Healthy: true}}
	d.KnownGood = func(_ context.Context, p release.Plan) (release.Plan, release.Evidence, error) {
		if p.Release != current.Plan.Release {
			return release.Plan{}, release.Evidence{}, domain.ErrStale
		}
		return old.Plan, good, nil
	}
	if _, err = c.Advance(ctx, a.ID, false, ""); !errors.Is(err, domain.ErrUnknown) {
		t.Fatal(err)
	}
	pending, err := c.State.Pending(ctx, a.ID)
	if err != nil || pending.Node != "staging" || !errors.Is(c.State.CheckOperation(ctx, captured, pending.Intent), domain.ErrStale) {
		t.Fatal(err)
	}
	if after := advance(""); after.State != "reconcile" || len(driver.actions) != 1 {
		t.Fatal(after.State, driver.actions)
	}
	if err = d.Reconcile(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	signal(advance(""), "verify_staging", "deployment")
	monitorReady = true
	approve("promotion_gate")
	if len(driver.actions) != 1 {
		t.Fatal("write replayed", driver.actions)
	}
	after := advance("production")
	if after.State != "queued" || len(driver.actions) != 2 {
		t.Fatal(after.State, driver.actions)
	}
	monitorReady = false
	parked := advance("")
	signal(parked, "verify_rollback", "deployment")
	if parked.Terminal() {
		t.Fatal("recovery reported before observation")
	}
	monitorReady = true
	done := advance("")
	if done.State != "rolled_back" || done.Usage.Turns != 5 || strings.Join(driver.actions, ",") != "staging-v2,production-v2,production-v1" || strings.Join(permitted, ",") != "deploy,promote,rollback" {
		t.Fatal(done.State, done.Reason, driver.actions, permitted)
	}
	if _, e = c.Read(ctx, done); e != nil {
		t.Fatal(e)
	}
}
