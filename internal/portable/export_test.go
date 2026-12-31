package portable

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
)

// SyntheticJournal exists only in test builds. The records use the existing
// in-memory protocol fixtures and have no provider or hosted check authority.
func SyntheticJournal(t *testing.T) (Run, Checkpoint) {
	t.Helper()
	x, s := syntheticState(t)
	pin := s.req.Digest()
	spec := savedAnswer(t, s, "spec", pin, narrative, time.Now().UTC().Add(-time.Minute))
	cp, _, e := x.Step(t.Context(), pin, "spec")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = x.Export(pin, cp.Manifest, domain.Key("project")); e == nil {
		t.Fatal("unapproved report")
	}
	if _, e = x.Approve(pin, cp.Subject, cp.Manifest, "example-review"); e != nil {
		t.Fatal(e)
	}
	d, e := s.approval(spec, cp.Manifest)
	if e != nil {
		t.Fatal(e)
	}
	savedAnswer(t, s, "implement", domain.Key(pin, d), Source{testSource}, time.Now().UTC())
	cp, _, e = x.Step(t.Context(), pin, "implement")
	if e != nil {
		t.Fatal(e)
	}
	return x, cp
}

func TestExportPortablePilot(t *testing.T) {
	x, cp := SyntheticJournal(t)
	target := domain.Key("authorized project")
	data, e := x.Export(cp.Request, cp.Manifest, target)
	if e != nil {
		t.Fatal(e)
	}
	for _, v := range []string{x.State, "example-review", domain.Key("salt"), domain.Key("operator"), domain.Key("test CLI"), "package main", specTask, devTask, "Account", "Salt", "CLI"} {
		if bytes.Contains(data, []byte(v)) {
			t.Fatal("private data in transfer")
		}
	}
	digest := domain.Hash(data)
	a, b, e := Receive(x.Ticket, data, digest, cp.Request, cp.Manifest, target)
	if e != nil || a.Tokens != 14 || !a.Valid() || a.CI != nil || a.StatusCode() != "waiting_for_independent_ci" {
		t.Fatal("bad observation", e)
	}
	if _, e = a.Review(b); e != nil {
		t.Fatal(e)
	}
	if _, e = a.CheckActions(t.Context(), x.Ticket, Actions{}); e == nil {
		t.Fatal("unbound check")
	}
	if _, _, e = Receive(x.Ticket, data, digest, cp.Request, cp.Manifest, domain.Key("other")); e == nil {
		t.Fatal("destination replay")
	}
	if _, _, e = Receive(x.Ticket, data, domain.Key("other"), cp.Request, cp.Manifest, target); e == nil {
		t.Fatal("wrong pin")
	}
	for _, change := range []func(*packet){
		func(p *packet) { p.Journal.Development.Thread = p.Journal.Spec.Thread },
		func(p *packet) { p.Journal.Development.Turn = p.Journal.Spec.Turn },
		func(p *packet) { p.Journal.Tokens++ },
		func(p *packet) { p.Journal.Decision = domain.Key("substitute") },
		func(p *packet) { p.Journal.Status = "portable_checks_passed" },
		func(p *packet) { p.Narrative.Security = "changed" },
		func(p *packet) { p.Journal.Approved = p.Journal.Approved.Add(time.Hour) },
	} {
		var v packet
		if e = json.Unmarshal(data, &v); e != nil {
			t.Fatal(e)
		}
		change(&v)
		bad, _ := json.Marshal(v)
		if _, _, e = Receive(x.Ticket, bad, domain.Hash(bad), cp.Request, cp.Manifest, target); e == nil {
			t.Fatal("altered data accepted")
		}
	}
	extra := append(append([]byte{}, data[:len(data)-1]...), []byte(`,"CI":{"Passed":3}}`)...)
	if _, _, e = Receive(x.Ticket, extra, domain.Hash(extra), cp.Request, cp.Manifest, target); e == nil {
		t.Fatal("accepted caller CI")
	}
	// Check the persisted projection against the original verifier's
	// synthetic proof shape. No GitHub request is made by this test.
	syntheticCheckDigest(t, a)
	b["review.html"] = []byte("other")
	if _, e = a.Review(b); e == nil {
		t.Fatal("changed design")
	}
	if e = os.WriteFile(filepath.Join(x.State, "main.go"), []byte("changed"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = x.Export(cp.Request, cp.Manifest, target); e == nil {
		t.Fatal("changed local candidate")
	}
}

// A mismatch between the existing job verifier and the archive would block
// all legitimate CI completions. Keep this fixture internal to the test.
func syntheticCheckDigest(t *testing.T, a Archive) {
	t.Helper()
	sha := strings.Repeat("b", 40)
	var head commit
	head.SHA = sha
	head.Parents = append(head.Parents, struct{ SHA string }{a.Base})
	head.Files = append(head.Files, struct{ Filename, Status string }{CandidatePath, "added"})
	r := runInfo{ID: 10, RunAttempt: 2, Path: workflow, Status: "completed", Conclusion: "success", Event: "push", HeadSHA: sha, HeadBranch: candidateBranch + "test"}
	r.Repository.FullName = repo
	list := jobs{Total: 2}
	for i, kind := range []string{"build", "qa"} {
		j := job{ID: int64(i + 1), Run: r.ID, Attempt: r.RunAttempt, HeadSHA: sha, Name: "PILOT-42 " + kind, Status: "completed", Conclusion: "success", Completed: time.Now().UTC()}
		for _, name := range []string{"Bind reviewed candidate", "Isolated " + kind} {
			j.Steps = append(j.Steps, struct{ Name, Status, Conclusion string }{name, "completed", "success"})
		}
		list.Jobs = append(list.Jobs, j)
	}
	e, err := r.verify(a.Checkpoint, sha, r.ID, r.RunAttempt, head, list)
	if err != nil {
		t.Fatal(err)
	}
	a.CI = &Checks{Actions{sha, r.ID, r.RunAttempt}, e.BuildJob, e.QAJob, e.Completed, e.Proof}
	if !a.Valid() || a.StatusCode() != "portable_checks_passed" {
		t.Fatal("receipt digest drift")
	}
	a.CI.SHA = strings.Repeat("c", 40)
	if a.Valid() {
		t.Fatal("changed commit accepted")
	}
}

func TestExportRedaction(t *testing.T) {
	for _, unsafe := range []string{"operator@example.invalid", "/Users/example/profile", "file at ~/notes", "auth.json"} {
		n := narrative
		n.Actor = unsafe
		if publicNarrative(n) {
			t.Fatal("sensitive narrative admitted")
		}
	}
	n := narrative
	n.Summary = "Check GET /ready & inspect the response."
	if !publicNarrative(n) {
		t.Fatal("public narrative was blocked")
	}
}
