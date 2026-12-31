package console

import (
	"database/sql"
	"errors"
	"github.com/obahamondev/Minka/internal/catalogcheck"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/portable"
	"github.com/obahamondev/Minka/internal/release"
	"testing"
	"time"
)

func TestCatalogStageBoundary(t *testing.T) {
	// Exercise the storage contract with deliberately invalid bytes. No
	// synthetic deployment, model turn or authorization is accepted here.
	db, e := sql.Open("sqlite3", ":memory:")
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	_, e = db.Exec("PRAGMA foreign_keys=ON; CREATE TABLE catalog_imports(workspace TEXT,project TEXT,ticket TEXT,revision INTEGER,PRIMARY KEY(workspace,project,ticket,revision));" + catalogStagesSchema)
	if e != nil {
		t.Fatal(e)
	}
	tx, e := db.Begin()
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback()
	a := portable.CatalogArchive{}
	a.CI = &catalogcheck.Evidence{Run: 15, Proof: domain.Key("test-checks")}
	q := &request{w: "workspace", p: "project", t: catalogTicket, tx: tx}
	raw := []byte("{}")
	insert := func() error {
		_, e := tx.Exec("INSERT INTO catalog_stages VALUES(?,?,?,1,4,?,?)", q.w, q.p, q.t, raw, q.stagePin(a, raw))
		return e
	}
	if e := insert(); e == nil {
		t.Fatal("missing catalog accepted")
	}
	if _, e = tx.Exec("INSERT INTO catalog_imports VALUES(?,?,?,1)", q.w, q.p, q.t); e != nil {
		t.Fatal(e)
	}
	if s, e := q.readStage(a); s != nil || e != nil {
		t.Fatal("new catalog has prior observation", e)
	}
	if e = insert(); e != nil {
		t.Fatal(e)
	}
	if s, e := q.readStage(a); !errors.Is(e, domain.ErrCorrupt) || s != nil {
		t.Fatal("unverified record accepted")
	}
	for _, statement := range []string{"DELETE FROM catalog_stages", "UPDATE catalog_stages SET run=5"} {
		if _, e = tx.Exec(statement); e == nil {
			t.Fatal("mutable delivery record")
		}
	}
	q.w = "other"
	if s, e := q.readStage(a); s != nil || e != nil {
		t.Fatal("cross-workspace disclosure", e)
	}
	if _, e := verifyStage(t.Context(), &CatalogStageInput{Run: 15, Artifact: domain.Key("archive"), StageZIP: raw, SmokeZIP: raw}, a, time.Now()); !errors.Is(e, domain.ErrInvalid) {
		t.Fatal("candidate CI re-used as stage")
	}
}

func TestStageIsSeparateFromPromotion(t *testing.T) {
	a := observedRun{CI: &portable.Checks{}}
	a.Ticket = catalogTicket
	if phase, _ := portablePhase(a); phase != "qa_review" || portableLinks(a)["deployment"] != "release_pending" {
		t.Fatal("missing release not pending")
	}
	if phaseFor("deploy") != "deploy" {
		t.Fatal("unknown deployment phase")
	}
	// Presentation contract only. No receipt is imported or stored.
	a.stage = &stageObservation{Facts: release.CatalogStageFacts{HTTPChecks: 25, DirectChecks: 10}}
	if phase, seq := portablePhase(a); phase != "deploy" || seq != 3 {
		t.Fatal("stage phase")
	}
	dag := portableDAG(a)
	d := portableLinks(a)["stage"].(object)
	if dag[len(dag)-1]["state"] != stagedCatalog || d["traffic_promoted"] != false || d["deployment_authorized"] != false || d["live_probe"] != false {
		t.Fatal("observed stage obtained authority")
	}
}
