package store

import (
	"github.com/obahamondev/Minka/internal/workflow"
	"testing"
)

func TestMissedSignal(t *testing.T) {
	db := database(t)
	i, w, p := seed(t)
	w.Mode = "preview"
	ctx := t.Context()
	a, e := db.Admit(ctx, i, "initial", w, p)
	if e != nil {
		t.Fatal(e)
	}
	if e = db.write(ctx, func(tx *transaction) error {
		run, e := tx.load(a.ID)
		if e != nil {
			return e
		}
		return tx.wait(run, workflow.Node{ID: "ci", Kind: "check"}, "source_signal", &Watch{Binding: i.Binding, Scope: p.Policy, Head: p.Base, Pull: 2})
	}); e != nil {
		t.Fatal(e)
	}
	if out, e := db.Recover(ctx, 5); e != nil || len(out) > 0 {
		t.Fatal("early poll", e)
	}
	if _, e = db.db.Exec("UPDATE runs SET snapshot=json_set(snapshot,'$.Wait.InspectAt',1)"); e != nil {
		t.Fatal(e)
	}
	if out, e := db.Recover(ctx, 5); e != nil || len(out) != 1 || out[0].State != "queued" || out[0].Reason != "inspection_due" {
		t.Fatal(out, e)
	}
	if run, e := db.Load(ctx, a.ID); e != nil || run.Usage.Turns != 0 || run.Wait != nil || run.Active != "" {
		t.Fatal("worker consumed", e)
	}
}
