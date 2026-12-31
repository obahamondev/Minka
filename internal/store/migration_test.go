package store

import (
	"errors"
	"net/url"
	"testing"

	"github.com/obahamondev/Minka/internal/domain"
)

func TestCopySnapshot(t *testing.T) {
	ctx := t.Context()
	src, dst := database(t), database(t)
	id := admit(t, src)
	l := claim(t, src, id)
	proof := domain.Key("sealed")
	if e := dst.importSnapshot(ctx, src, proof); !errors.Is(e, domain.ErrBusy) {
		t.Fatal("copied active controller", e)
	}
	ok(t, src, l)
	if e := dst.importSnapshot(ctx, src, proof); e != nil {
		t.Fatal(e)
	}
	if e := dst.importSnapshot(ctx, src, proof); !errors.Is(e, domain.ErrConflict) {
		t.Fatal("overwrote target", e)
	}
	if e := dst.Cancel(ctx, id); e != nil {
		t.Fatal(e)
	}
	events, e := dst.Events(ctx, id)
	if e != nil || len(events) != 4 || events[3].Seq != 4 || events[3].State != "canceled" {
		t.Fatal(events, e)
	}
	before, e := src.Load(ctx, id)
	if e != nil || before.State != "queued" || before.Version != 3 {
		t.Fatal("modified source", e)
	}
}
func TestConnectionProfile(t *testing.T) {
	for suffix, ok := range map[string]bool{
		"?sslmode=verify-full":                 true,
		"?sslmode=verify-full&sslmode=disable": false,
		"?sslmode=require":                     false,
		"?sslmode=verify-full&host=other":      false,
		"?sslmode=verify-full&options=unsafe":  false,
		"?sslmode=verify-full#other":           false,
	} {
		u, e := url.Parse("postgresql://operator@db.invalid:5432/minka" + suffix)
		if e != nil || validPostgres(u) != ok {
			t.Fatal("unexpected connection policy", e)
		}
	}
}
