package store

import (
	"github.com/obahamondev/Minka/internal/artifacts"
	"testing"
)

func TestHistoricalAttempt(t *testing.T) {
	ctx := t.Context()
	db := database(t)
	id := admit(t, db)
	l := claim(t, db, id)
	objects, e := artifacts.Open(t.TempDir() + "/objects")
	if e != nil {
		t.Fatal(e)
	}
	defer objects.Close()
	digest, e := artifacts.Save(ctx, objects, artifacts.Manifest{Run: id, Epoch: l.Epoch, Input: l.Input, Schema: l.Node.Emits, Node: l.Node.ID}, artifacts.Bundle{"failure.log": []byte("test evidence")})
	if e != nil {
		t.Fatal(e)
	}
	if e = db.Complete(ctx, l, Outcome{Action: "blocked", Reason: "validation", Manifest: digest}); e != nil {
		t.Fatal(e)
	}
	r, e := db.Load(ctx, id)
	if e != nil {
		t.Fatal(e)
	}
	b, e := db.ReadAttempt(ctx, r, l.Node.ID, l.Epoch, objects)
	if e != nil || string(b["failure.log"]) != "test evidence" {
		t.Fatal(e)
	}
	if _, e = db.ReadAttempt(ctx, r, "spec", l.Epoch, objects); e == nil {
		t.Fatal("cross-node read")
	}
	if _, e = db.Audit(ctx, id, objects); e != nil {
		t.Fatal(e)
	}
}
