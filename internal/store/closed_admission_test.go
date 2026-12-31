package store

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/obahamondev/Minka"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/workflow"
)

func TestClosedAdmissionIsSingleAndImmutable(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "state.sqlite")
	ctx := t.Context()
	item, _, p := seed(t)
	item.Revision = "r1"
	p.Version, p.Target, p.Build, p.Scenario = "console-v1", "inbox", "disabled", "intake"
	w, err := workflow.Parse(minka.PreviewWorkflow())
	if err != nil {
		t.Fatal(err)
	}
	revision := domain.Key("synthetic revision")
	key := domain.Key("admission.v1", revision)
	id := domain.Key(item.Ref.Key(), domain.Key(w, p, item))
	read := func(ctx context.Context, now int64) (ClosedAdmission, error) {
		return InspectAdmission(ctx, dir, id, item, p, w.Hash(), revision, 1, now)
	}
	now := func() int64 { return time.Now().Unix() }
	if _, e := read(ctx, now()); e == nil {
		t.Fatal("accepted missing ledger")
	}
	if _, e := os.Stat(path); !os.IsNotExist(e) {
		t.Fatal("created ledger")
	}
	open := func() *DB {
		s, e := SQLite(ctx, path)
		if e != nil {
			t.Fatal(e)
		}
		return s
	}
	db := open()
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			a, e := db.Admit(ctx, item, key, w, p)
			if e != nil || a.ID != id || a.State != "queued" {
				t.Errorf("admission: %v", e)
			}
		})
	}
	wg.Wait()
	if e := db.Close(); e != nil {
		t.Fatal(e)
	}
	first, e := read(ctx, now())
	if e != nil || first.Delivery != key || first.Run != id || !domain.Digest(first.Evidence) {
		t.Fatal("expected original admission", e)
	}
	// A lost acknowledgement is reconciled against the durable inbox
	// after a process restart, with the same identity and no attempt.
	db = open()
	a, e := db.Admit(ctx, item, key, w, p)
	if e != nil || !a.Duplicate || a.ID != id {
		t.Fatal("lost acknowledgement", e)
	}
	if e = db.Close(); e != nil {
		t.Fatal(e)
	}
	image, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	for range 4 {
		wg.Go(func() {
			got, e := read(ctx, now())
			if e != nil || got != first {
				t.Errorf("unstable read: %v", e)
			}
		})
	}
	wg.Wait()
	data, e := os.ReadFile(path)
	entries, listErr := os.ReadDir(dir)
	if e != nil || listErr != nil || domain.Hash(data) != domain.Hash(image) || len(entries) != 1 {
		t.Fatal("read modified state")
	}
	if _, e = read(ctx, first.Deadline); e == nil {
		t.Fatal("expired")
	}
	canceled, stop := context.WithCancel(ctx)
	stop()
	if _, e = read(canceled, now()); e == nil {
		t.Fatal("ignored cancellation")
	}
	for name, mutation := range map[string]string{
		"wrong receipt":    "UPDATE event_inbox SET payload_hash='other'",
		"extra delivery":   "INSERT INTO event_inbox SELECT source,'second',payload_hash,received,run_id FROM event_inbox",
		"revoked policy":   "INSERT INTO revocations SELECT policy_hash,1 FROM tracker_bindings",
		"changed snapshot": "UPDATE runs SET snapshot=json_set(snapshot,'$.LeaseUntil',1)",
		"missing audit":    "DELETE FROM outbox",
		"unknown ack":      "UPDATE outbox SET state='unknown'",
		"foreign head":     "UPDATE work_items SET current_run='other'",
		"active slot":      "INSERT INTO slots SELECT 'writer',id,1,9999999999 FROM runs",
		"uncertain effect": "INSERT INTO operations SELECT 'op',id,'spec','intent','started','' FROM runs",
	} {
		t.Run(name, func(t *testing.T) {
			if err := os.WriteFile(path, image, 0600); err != nil {
				t.Fatal(err)
			}
			db := open()
			_, err := db.db.Exec(mutation)
			if closeErr := db.Close(); err != nil || closeErr != nil {
				t.Fatal(err, closeErr)
			}
			if got, e := read(ctx, now()); e == nil || got != (ClosedAdmission{}) ||
				(name == "unknown ack" || name == "uncertain effect") && e != domain.ErrUnknown {
				t.Fatal("unsafe admission")
			}
		})
	}
}
