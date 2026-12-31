package store

import (
	"errors"
	"github.com/obahamondev/Minka/internal/domain"
	"testing"
	"time"
)

// A one-row dispatch page must still reach a lower-priority eligible ticket.
// Called from the identical SQLite and TLS PostgreSQL parity contract.
func checkQueueScope(t *testing.T, s *DB) {
	t.Helper()
	ctx := t.Context()
	item, w, p := seed(t)
	item.Binding = "local:queue"
	priority := 0
	item.Priority = &priority
	item.Native = "inbox"
	inbox := p
	inbox.Target = "inbox"
	r, e := s.Admit(ctx, item, "queue-inbox", w, inbox)
	if e != nil {
		t.Fatal(e)
	}
	if l, e := s.Claim(ctx, r.ID, time.Minute); l != nil || !errors.Is(e, domain.ErrDenied) {
		t.Fatal("claimed intake-only item", e)
	}
	item.Native = "other"
	preview := w
	preview.Mode = "preview"
	if _, e = s.Admit(ctx, item, "queue-preview", preview, p); e != nil {
		t.Fatal(e)
	}
	item.Native = "dependent"
	item.BlockedBy = []domain.Ref{{Binding: item.Binding, Native: "prerequisite"}}
	dep, e := s.Admit(ctx, item, "queue-dependent", w, p)
	if e != nil || dep.State != "waiting" {
		t.Fatal(dep, e)
	}
	item.Native = "prerequisite"
	item.BlockedBy = nil
	priority = 1
	first, e := s.Admit(ctx, item, "queue-ready", w, p)
	if e != nil {
		t.Fatal(e)
	}
	check := func(expected string) {
		t.Helper()
		ids, e := s.DispatchQueue(ctx, time.Now().Unix(), 1, true)
		if e != nil || len(ids) != 1 || ids[0] != expected {
			t.Fatal("dispatch page", ids, expected, e)
		}
	}
	check(first.ID)
	if e = s.write(ctx, func(tx *transaction) error {
		r, e := tx.load(first.ID)
		if e != nil {
			return e
		}
		return tx.stop(r, "fixture_verified", "test_dependency")
	}); e != nil {
		t.Fatal(e)
	}
	check(dep.ID)
	if e = s.Cancel(ctx, dep.ID); e != nil {
		t.Fatal(e)
	}
}
