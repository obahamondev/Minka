package store

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
)

func TestHostedPostgres(t *testing.T) {
	dsn := os.Getenv("MINKA_TEST_EMPTY_POSTGRES")
	if dsn == "" {
		t.Skip("requires disposable PostgreSQL with verified TLS")
	}
	db, e := Postgres(t.Context(), dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	var tls bool
	if e = db.db.QueryRowContext(t.Context(), "SELECT ssl FROM pg_stat_ssl WHERE pid=pg_backend_pid()").Scan(&tls); e != nil || !tls {
		t.Fatal("TLS required", e)
	}
}

// Same public storage operations for SQLite and PostgreSQL. No model,
// template generator, tester or deployment is invoked by this contract.
func TestStorageParity(t *testing.T) {
	t.Run("SQLite", func(t *testing.T) { parity(t, database(t)) })
	t.Run("PostgreSQL", func(t *testing.T) {
		dsn := os.Getenv("MINKA_TEST_EMPTY_POSTGRES")
		if dsn == "" {
			t.Skip("requires isolated TLS database")
		}
		db, e := Postgres(t.Context(), dsn)
		if e != nil {
			t.Fatal(e)
		}
		defer db.Close()
		parity(t, db)
	})
}
func parity(t *testing.T, s *DB) {
	t.Helper()
	ctx, stop := context.WithTimeout(t.Context(), 15*time.Second)
	defer stop()
	item, w, p := seed(t)
	checkQueueScope(t, s)
	item.Native = "storage-100"
	a, e := s.Admit(ctx, item, "storage-delivery", w, p)
	if e != nil {
		t.Fatal(e)
	}
	lease, e := s.StartPoll(ctx, item.Binding, p.Policy, "")
	if e != nil {
		t.Fatal(e)
	}
	if e = s.FinishPoll(ctx, lease, "", 0); e != nil {
		t.Fatal(e)
	}
	dup, e := s.Admit(ctx, item, "storage-retry", w, p)
	if e != nil || !dup.Duplicate || a.ID != dup.ID {
		t.Fatal(dup, e)
	}
	if expired, e := s.Recover(ctx, 5); e != nil || len(expired) != 0 {
		t.Fatal(expired, e)
	}
	signal := Signal{Watch: Watch{Binding: item.Binding, Head: p.Base, Scope: p.Policy}, Kind: "checks", Delivery: "checks-event", Digest: domain.Key("notice")}
	if count, e := s.Notify(ctx, signal); e != nil || count != 0 {
		t.Fatal("unexpected wake", count, e)
	}
	ids, e := s.Queue(ctx, time.Now().Unix(), 100)
	if e != nil || len(ids) == 0 {
		t.Fatal(ids, e)
	}
	slots := make(chan *Lease, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			l, e := s.Claim(ctx, a.ID, time.Minute)
			if errors.Is(e, domain.ErrBusy) {
				return
			}
			if e != nil || l == nil {
				t.Error(e)
				return
			}
			slots <- l
		})
	}
	wg.Wait()
	if len(slots) != 1 {
		t.Fatalf("claimed %d leases", len(slots))
	}
	l := <-slots
	if e = s.Renew(ctx, *l, time.Minute); e != nil {
		t.Fatal(e)
	}
	if e = s.Complete(ctx, *l, Outcome{Manifest: domain.Key("item"), Action: "ok"}); e != nil {
		t.Fatal(e)
	}
	if e = s.Renew(ctx, *l, time.Minute); !errors.Is(e, domain.ErrStale) {
		t.Fatal(e)
	}
	for range 2 {
		ok(t, s, claim(t, s, a.ID))
	}
	if l, e := s.Claim(ctx, a.ID, time.Minute); e != nil || l != nil {
		t.Fatal(e)
	}
	r, e := s.Load(ctx, a.ID)
	if e != nil || r.Wait == nil || r.Wait.Node != "spec_gate" || r.Active != "" {
		t.Fatal(e)
	}
	cache := &StageCache{}
	expected := []StageBinding{{ID: a.ID, Item: item, Profile: p, Workflow: w.Hash()}}
	view, e := s.ProjectStages(ctx, expected, cache)
	if e != nil || view[a.ID] != r.Stage() || view[a.ID].Node != "spec_gate" {
		t.Fatal("waiting gate projection", e)
	}
	d := Decision{Run: a.ID, Subject: r.Wait.Subject, Actor: "test", Delivery: "parity-grant", Allow: true}
	for range 2 {
		if e = s.Decide(ctx, d); e != nil {
			t.Fatal(e)
		}
	}
	impl := claim(t, s, a.ID)
	if _, e = s.BeginOperation(ctx, impl, domain.Key("write")); e != nil {
		t.Fatal(e)
	}
	if e = s.Complete(ctx, impl, Outcome{Action: "ok", Manifest: domain.Key("candidate")}); e != nil {
		t.Fatal(e)
	}
	r, e = s.Load(ctx, a.ID)
	if e != nil || r.State != "reconcile" {
		t.Fatal(e)
	}
	updated, e := s.ProjectStages(ctx, expected, cache)
	if e != nil || updated[a.ID] != r.Stage() || updated[a.ID].Version <= view[a.ID].Version {
		t.Fatal("stale projection during reconciliation", e)
	}
	pending, e := s.Pending(ctx, r.ID)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.Resolve(ctx, pending, domain.Key("confirmed")); e != nil {
		t.Fatal(e)
	}
	if e = s.Cancel(ctx, a.ID); e != nil {
		t.Fatal(e)
	}
	events, e := s.Events(ctx, a.ID)
	if e != nil || len(events) == 0 || events[len(events)-1].State != "canceled" {
		t.Fatal(e)
	}
	for i, ev := range events {
		if ev.Version != int64(i+1) || i > 0 && events[i-1].Seq >= ev.Seq {
			t.Fatal("ledger order")
		}
	}
}
