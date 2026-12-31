package engine

import (
	"context"
	"errors"
	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/store"
	"github.com/obahamondev/Minka/internal/workflow"
	"os"
	"path/filepath"
	"testing"
)

func setup(t *testing.T, scenario string) (*Controller, string) {
	t.Helper()
	ctx := t.Context()
	dir := t.TempDir()
	db, e := store.SQLite(ctx, filepath.Join(dir, "state"))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { db.Close() })
	cas, e := artifacts.Open(filepath.Join(dir, "cas"))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { cas.Close() })
	c := &Controller{State: db, Objects: cas, Worker: &Fixture{db, cas, dir}}
	b, e := os.ReadFile("../../workflows/mvp.yaml")
	if e != nil {
		t.Fatal(e)
	}
	w, e := workflow.Parse(b)
	if e != nil {
		t.Fatal(e)
	}
	b, e = os.ReadFile("../../testdata/health.json")
	if e != nil {
		t.Fatal(e)
	}
	var i domain.Item
	if e = domain.Strict(b, &i); e != nil {
		t.Fatal(e)
	}
	a, e := db.Admit(ctx, i, "delivery", w, FixtureProfile(i.Project, scenario))
	if e != nil {
		t.Fatal(e)
	}
	return c, a.ID
}
func TestAlternativeRoutes(t *testing.T) {
	for scenario, state := range map[string]string{"quota": "blocked", "needs_input": "blocked", "duplicate": "duplicate", "reject": "rejected", "investigate": "report_delivered", "split": "waiting"} {
		t.Run(scenario, func(t *testing.T) {
			c, id := setup(t, scenario)
			r, e := c.Advance(t.Context(), id, true, "")
			if e != nil || r.State != state || r.Records["implement"].Epoch != 0 || r.Active != "" {
				t.Fatal(e, r.State)
			}
			if scenario == "split" && r.Wait.Node != "children" {
				t.Fatal("parent not parked")
			}
		})
	}
}
func TestReworkBoundToNewCandidate(t *testing.T) {
	c, id := setup(t, "qa-red-once")
	ctx := t.Context()
	first, e := c.Advance(ctx, id, true, "implement")
	if e != nil {
		t.Fatal(e)
	}
	prev, e := c.Read(ctx, first)
	if e != nil {
		t.Fatal(e)
	}
	r, e := c.Advance(ctx, id, true, "review")
	if e != nil {
		t.Fatal(e)
	}
	next, e := c.Read(ctx, r)
	if e != nil {
		t.Fatal(e)
	}
	if r.Usage.Rework != 1 || r.Records["review"].State != "succeeded" || r.Records["spec"] != first.Records["spec"] || string(prev["implement"]["candidate.json"]) == string(next["implement"]["candidate.json"]) {
		t.Fatal(r.State, r.Usage)
	}
}
func TestRedCI(t *testing.T) {
	c, id := setup(t, "ci-red")
	r, e := c.Advance(t.Context(), id, true, "")
	if e != nil || r.State != "blocked" || r.Records["build"].Epoch != 0 || r.Reason != "failed_ci" {
		t.Fatal(e, r.State, r.Reason)
	}
}
func TestEventAndResume(t *testing.T) {
	c, id := setup(t, "ci-wait")
	ctx := t.Context()
	r, e := c.Advance(ctx, id, true, "")
	if e != nil || r.Wait == nil || r.Active != "" || r.Wait.Kind != "fixture-ci" {
		t.Fatal(e, r.State)
	}
	if e = c.State.Wake(ctx, id, r.Wait.Subject, "other", "one"); !errors.Is(e, domain.ErrStale) {
		t.Fatal(e)
	}
	for range 2 {
		if e = c.State.Wake(ctx, id, r.Wait.Subject, r.Wait.Kind, "event"); e != nil {
			t.Fatal(e)
		}
	}
	after, e := c.Advance(ctx, id, true, "ci")
	if e != nil || after.Usage.Turns != r.Usage.Turns || after.Records["ci"].State != "succeeded" {
		t.Fatal(e)
	}
}
func TestLostDeployReceipt(t *testing.T) {
	c, id := setup(t, "unknown-deploy")
	ctx := t.Context()
	r, e := c.Advance(ctx, id, true, "")
	if e != nil || r.State != "reconcile" {
		t.Fatal(e, r.State)
	}
	if e = c.Worker.(*Fixture).Inspect(ctx, id); e != nil {
		t.Fatal(e)
	}
	after, e := c.Advance(ctx, id, true, "")
	if e != nil || after.State != "fixture_verified" || after.Records["build"] != r.Records["build"] {
		t.Fatal(e, after.State)
	}
	events, e := c.State.Events(ctx, id)
	if e != nil {
		t.Fatal(e)
	}
	dispatch := 0
	for _, ev := range events {
		if ev.Event == "dispatch" {
			dispatch++
		}
	}
	if dispatch != 1 {
		t.Fatal("duplicate deploy dispatch")
	}
	c.Worker = nil
	replay, e := c.Advance(ctx, id, false, "")
	if e != nil || replay.Version != after.Version {
		t.Fatal(e)
	}
}
func TestTransientRefresh(t *testing.T) {
	c, id := setup(t, "green")
	c.Refresh = func(context.Context, *store.Run) error { return context.DeadlineExceeded }
	if _, e := c.Advance(t.Context(), id, true, ""); !errors.Is(e, context.DeadlineExceeded) {
		t.Fatal(e)
	}
	r, e := c.State.Load(t.Context(), id)
	if e != nil || r.State != "queued" || r.Usage.Turns != 0 {
		t.Fatal(e)
	}
}
