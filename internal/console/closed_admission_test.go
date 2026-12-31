package console

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/engine"
)

type reviewFixture struct {
	*installation
	scope             AdmissionScope
	grant             trackerGrant
	tracker           *testTracker
	creator, reviewer client
	bindingsDir       string
}

// Exercise the actual sessions, roles, provider reader, preview, confirmation
// and SQLite admission. Only provider responses are synthetic.
func reviewImport(t *testing.T) reviewFixture {
	t.Helper()
	a := setup(t)
	user := a.person("writer", true)
	reviewer := a.person("reviewer", false)
	w, p, path := user.project()
	user.grant(w, p, "admin", 0, reviewer)
	cfg := Config{Tracker: "github", Binding: "review", Repository: "example/isolated", Scope: "example/isolated",
		Branch: "main", Base: engine.Base, Model: "synthetic-model", Target: "local", Build: "go-binary", Approval: "manual",
		MaxTurns: 2, MaxSeconds: 600, MaxTokens: 8000, Files: []string{"main.go"}, Checks: []string{"TestReadiness", "TestMethod", "TestUnknown"}}
	g := trackerGrant{Workspace: w, Project: p, Actor: user.id, Provider: "github", Alias: cfg.Binding, Scope: cfg.Scope, Resource: "73", Repository: cfg.Repository,
		Branch: cfg.Branch, Base: cfg.Base, Revision: 1, Read: "reader.ref"}
	f := &testTracker{t: t, title: "Private provider title", body: "Untrusted remote description", updated: "2025-12-04T11:00:00Z", ready: true}
	f.install(a, g)
	user.call(200, path+"/configure", object{"config": cfg, "expected_version": 0})
	probe := user.call(200, path+"/connection", object{"expected_version": 1})["probe_id"]
	user.call(200, path+"/tracker/sync", object{"expected_version": 1, "probe_id": probe, "confirm_read": true})
	entry := user.call(200, path+"/tracker/sync", nil)["items"].([]any)[0].(object)
	draft := Draft{Title: "Inspect service availability", Context: "Loopback Go HTTP service. No storage, network calls or deployment.",
		Requirements: []string{"GET /healthz returns 200 with a JSON status of healthy"},
		Criteria:     []string{"HTTP 200 application/json status=healthy", "HTTP 405", "HTTP 404"}}
	input := object{"expected_version": 1, "probe_id": probe, "sync_id": entry["observed_in"], "id": entry["id"], "observed_revision": entry["revision"], "draft": draft}
	preview := user.call(200, path+"/tracker/imports/preview", input)
	input["preview_digest"], input["accepted"] = preview["preview_digest"], true
	// Interrupt the second commit, after the durable engine delivery.
	// The temporary trigger disappears when this test connection closes.
	if _, err := a.s.db.Exec(`CREATE TEMP TRIGGER lose_ack BEFORE UPDATE OF run_id ON admissions
       WHEN NEW.run_id IS NOT NULL BEGIN SELECT RAISE(ABORT,'dropped acknowledgement'); END`); err != nil {
		t.Fatal(err)
	}
	id := user.call(200, path+"/tracker/imports", input, "review-import")["ticket"].(string)
	row := user.call(200, path+"/tickets/"+id, nil)["ticket"].(object)
	if row["admission"] != "pending" || row["import"].(object)["state"] != "ready" {
		t.Fatal("invalid source", row["admission"])
	}
	s := AdmissionScope{w, p, id, user.id, reviewer.id, 1, row["revision_digest"].(string)}
	bindings := a.bindings.path
	if e := a.s.Close(); e != nil {
		t.Fatal(e)
	}
	if _, e := ReadClosedAdmission(t.Context(), a.root, bindings, s); e != domain.ErrUnknown {
		t.Fatal("missing reconciliation barrier", e)
	}
	file := filepath.Join(a.root, "runs-"+p, "state.sqlite")
	// Prove that the durable run already existed before restarting.
	var run string
	read, err := sql.Open("sqlite3", frozenURI(file))
	if err != nil {
		t.Fatal(err)
	}
	err = read.QueryRow("SELECT run_id FROM event_inbox WHERE delivery=?", domain.Key("admission.v1", s.RevisionDigest)).Scan(&run)
	if closeErr := read.Close(); err != nil || closeErr != nil || !domain.Digest(run) {
		t.Fatal("missing first commit", err, closeErr)
	}
	a.open()
	if n, e := a.Server.RecoverAdmissions(t.Context()); e != nil || n != 1 {
		t.Fatal("admission not reconciled", e, n)
	}
	var recovered string
	if e := a.s.db.QueryRow("SELECT run_id FROM admissions WHERE status='queued' AND ticket=?", id).Scan(&recovered); e != nil || run != recovered {
		t.Fatal("recovery replaced run", e)
	}
	return reviewFixture{a, s, g, f, user, reviewer, bindings}
}

func TestReadClosedAdmission(t *testing.T) {
	f := reviewImport(t)
	calls := f.tracker.calls
	read := func(s AdmissionScope) (AdmissionReview, error) {
		return ReadClosedAdmission(t.Context(), f.root, f.bindingsDir, s)
	}
	reject := func(t *testing.T, s AdmissionScope) {
		t.Helper()
		if obs, e := read(s); e == nil || obs.Ticket.Run != "" || obs.Read != "" {
			t.Fatal("unexpected review")
		}
	}
	reject(t, f.scope)
	if e := f.s.Close(); e != nil {
		t.Fatal(e)
	}
	first, err := read(f.scope)
	if err != nil || first.Ledger.Run != first.Ticket.Run || !domain.Digest(first.Read) || !domain.Digest(first.Members) || !domain.Digest(first.Source) {
		t.Fatal("missing review", err)
	}
	if data, e := json.Marshal(first); e != nil || string(data) != "{}" {
		t.Fatal("exported private records")
	}
	f.open()
	if n, e := f.Server.RecoverAdmissions(t.Context()); e != nil || n != 0 {
		t.Fatal("read scheduled work")
	}
	if e := f.s.Close(); e != nil {
		t.Fatal(e)
	}
	again, err := read(f.scope)
	if err != nil || again.Ledger != first.Ledger || again.Read != first.Read || again.Source != first.Source || again.Members != first.Members {
		t.Fatal("restart changed receipt", err)
	}
	for _, alter := range []func(*AdmissionScope){
		func(s *AdmissionScope) { s.Creator, s.Reviewer = s.Reviewer, s.Creator },
		func(s *AdmissionScope) { s.Reviewer = s.Creator },
		func(s *AdmissionScope) { s.Reviewer = rand.Text() },
		func(s *AdmissionScope) { s.Workspace = rand.Text() },
		func(s *AdmissionScope) { s.Project = rand.Text() },
		func(s *AdmissionScope) { s.Ticket = rand.Text() },
		func(s *AdmissionScope) { s.Revision++ },
		func(s *AdmissionScope) { s.RevisionDigest = domain.Key("different") },
	} {
		s := f.scope
		alter(&s)
		reject(t, s)
	}

	// Restore only this disposable test database between mutations.
	for label, mutation := range map[string]string{
		"expired probe":           "UPDATE connections SET expires=1",
		"expired page":            "UPDATE tracker_polls SET updated=1",
		"detached probe":          "UPDATE tracker_polls SET probe='other'",
		"missing sync event":      "DELETE FROM events WHERE kind='tracker_sync'",
		"changed author":          "UPDATE events SET actor=(SELECT user_id FROM members WHERE role='admin') WHERE kind='tracker_issue_imported'",
		"lost confirmation":       "UPDATE tickets SET preview='other'",
		"missing admission event": "DELETE FROM events WHERE kind='engine_admitted'",
		"unknown dependencies":    "UPDATE tracker_items SET summary=json_set(summary,'$.dependencies_clear',json('false'))",
		"changed state":           "UPDATE tracker_items SET summary=json_set(summary,'$.state','closed')",
		"revoked policy":          "UPDATE projects SET version=2",
		"conflicting origin":      "UPDATE issue_deliveries SET pin='other'",
		"wrong read scope":        "UPDATE connections SET receipt=json_set(receipt,'$.verified_reads',json_array('metadata'))",
	} {
		t.Run(label, func(t *testing.T) {
			base := filepath.Join(f.root, "console.sqlite")
			image, err := os.ReadFile(base)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := os.WriteFile(base, image, 0600); err != nil {
					t.Fatal(err)
				}
			}()
			db, err := sql.Open("sqlite3", base)
			if err != nil {
				t.Fatal(err)
			}
			r, err := db.Exec(mutation)
			if closeErr := db.Close(); err != nil || closeErr != nil {
				t.Fatal(err, closeErr)
			}
			if n, _ := r.RowsAffected(); n != 1 {
				t.Fatal("mutation missed source")
			}
			reject(t, f.scope)
		})
	}
	f.open()
	f.creator.grant(f.scope.Workspace, f.scope.Project, "editor", 1, f.reviewer)
	if e := f.s.Close(); e != nil {
		t.Fatal(e)
	}
	reject(t, f.scope)
	f.open()
	f.creator.grant(f.scope.Workspace, f.scope.Project, "admin", 2, f.reviewer)
	if e := f.s.Close(); e != nil {
		t.Fatal(e)
	}
	if newer, e := read(f.scope); e != nil || newer.Members == first.Members {
		t.Fatal("membership version reused", e)
	}
	if e := os.Remove(filepath.Join(f.bindingsDir, f.grant.Read)); e != nil {
		t.Fatal(e)
	}
	reject(t, f.scope)
	if f.tracker.calls != calls || f.tracker.writes != 0 {
		t.Fatal("provider called during inspection")
	}
}
