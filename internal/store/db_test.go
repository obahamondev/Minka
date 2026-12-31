package store

import (
	"context"
	"errors"
	"fmt"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/workflow"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func seed(t *testing.T) (domain.Item, workflow.Workflow, Profile) {
	t.Helper()
	raw, e := os.ReadFile("../../testdata/health.json")
	if e != nil {
		t.Fatal(e)
	}
	var item domain.Item
	if e = domain.Strict(raw, &item); e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile("../../workflows/mvp.yaml")
	if e != nil {
		t.Fatal(e)
	}
	w, e := workflow.Parse(b)
	if e != nil {
		t.Fatal(e)
	}
	return item, w, Profile{item.Project, "v1", domain.Key("policy"), "18aa8b079a5f5f251788b77a7f87091be63d31f0", "local", "go", "green"}
}
func database(t *testing.T) *DB {
	t.Helper()
	s, e := SQLite(t.Context(), filepath.Join(t.TempDir(), "state.db"))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { s.Close() })
	return s
}
func admit(t *testing.T, s *DB) string {
	t.Helper()
	i, w, p := seed(t)
	a, e := s.Admit(t.Context(), i, "d", w, p)
	if e != nil {
		t.Fatal(e)
	}
	return a.ID
}
func claim(t *testing.T, s *DB, id string) Lease {
	t.Helper()
	l, e := s.Claim(t.Context(), id, time.Minute)
	if e != nil || l == nil {
		t.Fatalf("claim: %v", e)
	}
	return *l
}
func ok(t *testing.T, s *DB, l Lease) {
	t.Helper()
	n := int64(4)
	if e := s.Complete(t.Context(), l, Outcome{Action: "ok", Manifest: domain.Key(l.Node.ID), Tokens: &n}); e != nil {
		t.Fatal(e)
	}
}
func TestInboxAndStale(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	id := admit(t, s)
	i, w, p := seed(t)
	for n := range 100 {
		a, e := s.Admit(ctx, i, fmt.Sprint(n), w, p)
		if e != nil || a.ID != id || !a.Duplicate {
			t.Fatal(e, a)
		}
	}
	old := i
	i.Revision = "v2"
	i.State = "closed"
	i.Updated = i.Updated.Add(time.Minute)
	a, e := s.Admit(ctx, i, "closed", w, p)
	if e != nil || a.State != "canceled" {
		t.Fatal(e, a)
	}
	late, e := s.Admit(ctx, old, "late", w, p)
	if e != nil || !late.Stale || late.ID != a.ID {
		t.Fatal(e, late)
	}
	i.Binding = "local:other"
	a2, e := s.Admit(ctx, i, "closed", w, p)
	if e != nil || a.ID == a2.ID {
		t.Fatal(e, a2)
	}
}
func TestAtomicOutbox(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	id := admit(t, s)
	if _, e := s.db.Exec("CREATE TRIGGER fail BEFORE INSERT ON outbox BEGIN SELECT RAISE(ABORT,'test'); END"); e != nil {
		t.Fatal(e)
	}
	if _, e := s.Claim(ctx, id, time.Minute); e == nil {
		t.Fatal("commit without outbox")
	}
	r, e := s.Load(ctx, id)
	if e != nil || r.Epoch != 0 || r.Version != 1 {
		t.Fatal(e)
	}
	events, e := s.Events(ctx, id)
	if e != nil || len(events) != 1 {
		t.Fatal(e)
	}
}
func TestConcurrentFencing(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "db")
	a, e := SQLite(ctx, path)
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	id := admit(t, a)
	b, e := SQLite(ctx, path)
	if e != nil {
		t.Fatal(e)
	}
	defer b.Close()
	var wg sync.WaitGroup
	winners := make(chan Lease, 2)
	for _, s := range []*DB{a, b} {
		wg.Go(func() {
			l, e := s.Claim(ctx, id, time.Minute)
			if e == nil && l != nil {
				winners <- *l
			} else if !errors.Is(e, domain.ErrBusy) {
				t.Error(e)
			}
		})
	}
	wg.Wait()
	close(winners)
	if len(winners) != 1 {
		t.Fatal(len(winners))
	}
	stale := <-winners
	if _, e = a.db.Exec("UPDATE slots SET expires=0; UPDATE runs SET snapshot=json_set(snapshot,'$.LeaseUntil',0)"); e != nil {
		t.Fatal(e)
	}
	fresh := claim(t, b, id)
	if e = a.Complete(ctx, stale, Outcome{Action: "ok", Manifest: domain.Key(1)}); !errors.Is(e, domain.ErrStale) {
		t.Fatal(e)
	}
	if _, e = a.BeginOperation(ctx, stale, domain.Key("fake")); !errors.Is(e, domain.ErrStale) {
		t.Fatal(e)
	}
	ok(t, b, fresh)
	if e = a.Cancel(ctx, id); e != nil {
		t.Fatal(e)
	}
}
func TestGrantAndUnknown(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	id := admit(t, s)
	for range 3 {
		ok(t, s, claim(t, s, id))
	}
	if l, e := s.Claim(ctx, id, time.Minute); l != nil || e != nil {
		t.Fatal(e)
	}
	r, e := s.Load(ctx, id)
	if e != nil || r.Wait == nil || r.Active != "" || r.Usage.Turns != 2 {
		t.Fatal(e)
	}
	d := Decision{Run: id, Subject: domain.Key("other"), Actor: "fixture", Delivery: "1", Allow: true}
	if e = s.Decide(ctx, d); !errors.Is(e, domain.ErrStale) {
		t.Fatal(e)
	}
	d.Subject = r.Wait.Subject
	for range 2 {
		if e = s.Decide(ctx, d); e != nil {
			t.Fatal(e)
		}
	}
	l := claim(t, s, id)
	intent := domain.Key("request")
	if _, e = s.BeginOperation(ctx, l, intent); e != nil {
		t.Fatal(e)
	}
	if _, e = s.BeginOperation(ctx, l, intent); !errors.Is(e, domain.ErrUnknown) {
		t.Fatal(e)
	}
	if e = s.Cancel(ctx, id); e != nil {
		t.Fatal(e)
	}
	if e = s.Confirm(ctx, l, domain.Key("late")); !errors.Is(e, domain.ErrStale) {
		t.Fatal(e)
	}
	pending, e := s.Pending(ctx, id)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.Resolve(ctx, pending, domain.Key("verified")); e != nil {
		t.Fatal(e)
	}
	r, e = s.Load(ctx, id)
	if e != nil || r.State != "canceled" {
		t.Fatal(e)
	}
}
func TestPostgresContract(t *testing.T) {
	dsn := os.Getenv("MINKA_TEST_EMPTY_POSTGRES")
	if dsn == "" {
		t.Skip("requires an isolated test database with verify-full")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	s, e := Postgres(ctx, dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	id := admit(t, s)
	ok(t, s, claim(t, s, id))
}
