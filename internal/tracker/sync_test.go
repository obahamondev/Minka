package tracker

import (
	"context"
	"errors"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/store"
	"github.com/obahamondev/Minka/internal/workflow"
	"os"
	"path/filepath"
	"testing"
)

type lost struct {
	Adapter
	writes int
}

func (l *lost) Update(context.Context, domain.Item, Patch, string) (string, error) {
	l.writes++
	return "", domain.ErrUnknown
}
func TestTrackerOutbox(t *testing.T) {
	ctx := t.Context()
	db, e := store.SQLite(ctx, filepath.Join(t.TempDir(), "state"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	raw, e := os.ReadFile("../../workflows/mvp.yaml")
	if e != nil {
		t.Fatal(e)
	}
	w, e := workflow.Parse(raw)
	if e != nil {
		t.Fatal(e)
	}
	w.Mode = "preview"
	raw, e = os.ReadFile("../../testdata/health.json")
	if e != nil {
		t.Fatal(e)
	}
	var item domain.Item
	if e = domain.Strict(raw, &item); e != nil {
		t.Fatal(e)
	}
	item.Body = ""
	mock := &lost{}
	s := Intake{mock, db, w, store.Profile{Project: item.Project, Version: "v1", Policy: domain.Key("policy"), Base: "431dff1773ff8d991c3494966511c099733a6c0e", Target: "preview", Build: "go", Scenario: "test"}}
	a, e := s.accept(ctx, Event{"event", item})
	if e != nil || a.State != "blocked" {
		t.Fatal(e)
	}
	if e = s.SyncOne(ctx, item.Binding); !errors.Is(e, domain.ErrUnknown) {
		t.Fatal(e)
	}
	if e = s.SyncOne(ctx, item.Binding); e == nil || mock.writes != 1 {
		t.Fatal("blind replay")
	}
	keys, e := db.Uncertain(ctx, store.TrackerTarget(item.Binding))
	if e != nil || len(keys) != 1 {
		t.Fatal(e)
	}
	if e = db.CloseProduction(ctx, a.ID, keys[0]); !errors.Is(e, domain.ErrDenied) {
		t.Fatal("invalid completion")
	}
}
