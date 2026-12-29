package portable

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/agent"
	"github.com/obahamondev/Minka/internal/catalogcheck"
	"github.com/obahamondev/Minka/internal/catalogspec"
	"github.com/obahamondev/Minka/internal/catalogwork"
	"github.com/obahamondev/Minka/internal/domain"
)

type forbidCatalogWorker struct{ t *testing.T }

func (w forbidCatalogWorker) Open(context.Context, string, *Report) (*Channel, error) {
	w.t.Fatal("attempted worker before pilot and authorization")
	return nil, domain.ErrDenied
}

func TestCatalogCannotStartFromMissingOrUnapprovedPilot(t *testing.T) {
	pilot, p := syntheticState(t)
	x := CatalogRun{Pilot: pilot, State: filepath.Join(t.TempDir(), "cat"), Worker: forbidCatalogWorker{t}, ControllerSHA: strings.Repeat("c", 40)}
	g := PilotGate{Request: p.req.Digest(), Manifest: domain.Key("unapproved"), SHA: strings.Repeat("b", 40), Run: 1, Attempt: 1}
	if pin, _, e := x.Prepare(t.Context(), x.ControllerSHA, g); !errors.Is(e, domain.ErrWait) || pin != "" {
		t.Fatal(pin, e)
	}
	if _, _, e := x.Prepare(t.Context(), p.req.Base, g); !errors.Is(e, domain.ErrInvalid) {
		t.Fatal(e)
	}
	if _, e := x.Status(domain.Key("request"), "es"); e == nil {
		t.Fatal("unbound catalog")
	}
	if _, e := x.Status(domain.Key("request"), "fr"); !errors.Is(e, domain.ErrInvalid) {
		t.Fatal("bad locale")
	}
	if _, e := os.Stat(x.State); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("created catalog before admission")
	}
	if _, _, e := x.Step(t.Context(), domain.Key("local"), "implement"); e == nil {
		t.Fatal("entered development without journal")
	}
	if _, e := x.Approve(domain.Key("local"), domain.Key("subject"), g.Manifest, "review"); e == nil {
		t.Fatal("approved a missing revision")
	}
}

func TestCatalogReviewProjectionAndBinding(t *testing.T) {
	// Exercise projection directly. This test never constructs a successful
	// provider check, Actions receipt, operator admission or runnable journal.
	root, e := openState(filepath.Join(t.TempDir(), "cat"), true)
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	r := catalogRequest{
		Base: strings.Repeat("d", 40), Ticket: catalogspec.TicketHash, Policy: catalogwork.Policy(), Model: catalogwork.Model,
		Tests: catalogcheck.ContractDigest(), Proof: domain.Key("local input"),
		Pilot: PilotGate{Request: domain.Key("request"), Manifest: domain.Key("manifest"), SHA: strings.Repeat("a", 40), Run: 1, Attempt: 1},
	}
	if !r.valid() {
		t.Fatal("bad contract pins")
	}
	s := catalogState{state: state{Root: root}, request: r, prior: Checkpoint{Development: &Turn{Thread: domain.Key("other")}}}
	pin := r.digest()
	answer := map[string]string{"Summary": "A signed-in owner stores items and text files.", "Outcome": "An owner can find each private item after a reload.", "Decision": "Host the interface and handler on the same origin.", "Alternative": "An external API needs cross-origin safeguards."}
	rec := savedAnswer(t, s.state, "spec", pin, answer, time.Now().UTC().Add(-time.Minute))
	if domain.Sensitive([]byte(catalogwork.Task+string(rec.Answer))) || !json.Valid(catalogwork.Schema()) {
		t.Fatal("would fail transport validation")
	}
	b, e := s.renderReview(rec.Answer)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.files("review", b, true); e != nil {
		t.Fatal(e)
	}
	got, m, e := s.reviewCatalog()
	if e != nil || m != manifest(b) || got.Proof != rec.Proof || !domain.Digest(m) {
		t.Fatal(m, e)
	}
	view, e := s.catalogView().read("es")
	if e != nil || view.Ticket != "CAT-18" || view.Manifest != m || view.Status != "waiting_for_review" ||
		view.Tokens == nil || *view.Tokens != rec.Proof.Tokens || view.Deadline == nil || !view.Deadline.Equal(rec.Proof.Started.Add(30*time.Minute)) ||
		view.Proof != "" || view.SettledUSD != nil || stateOf(t, view, "build") != "not_checked" || stateOf(t, view, "deploy") != "not_checked" {
		t.Fatal("invalid catalog observation", e)
	}
	if _, e = s.approved(got, m); e == nil {
		t.Fatal("unrecorded decision")
	}
	before := s.approvalPin(rec, m)
	if before == s.approvalPin(rec, domain.Key("another")) {
		t.Fatal("manifest not bound")
	}
	s.request.Pilot.Attempt++
	if s.request.digest() == pin || before == s.approvalPin(rec, m) {
		t.Fatal("prior admission not bound")
	}
	if _, _, e = s.reviewCatalog(); e == nil {
		t.Fatal("changed parent accepted")
	}
	s.request = r
	if e = s.Remove("review/architecture.json"); e != nil {
		t.Fatal(e)
	}
	if _, _, e = s.reviewCatalog(); !errors.Is(e, domain.ErrCorrupt) {
		t.Fatal("missing file allowed", e)
	}
	if e = s.files("review", b, true); e != nil {
		t.Fatal("recovery", e)
	}
	if e = s.write("review/unreviewed.json", []byte("{}")); e != nil {
		t.Fatal(e)
	}
	if _, _, e = s.reviewCatalog(); !errors.Is(e, domain.ErrCorrupt) {
		t.Fatal("extra file allowed", e)
	}
	if e = s.Remove("review/unreviewed.json"); e != nil {
		t.Fatal(e)
	}
	if e = s.WriteFile("review/architecture.json", []byte("{}"), 0600); e != nil {
		t.Fatal(e)
	}
	if e = s.files("review", b, true); !errors.Is(e, domain.ErrCorrupt) {
		t.Fatal("overwrote a changed review", e)
	}
}

func TestCatalogNestedTreeNeverAcceptsExtraFilesOrLinks(t *testing.T) {
	root, e := openState(filepath.Join(t.TempDir(), "cat"), true)
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	s := catalogState{state: state{Root: root}}
	b := catalogwork.Infrastructure()
	for _, name := range catalogwork.Paths() {
		if _, ok := b[name]; !ok {
			b[name] = []byte("inert parser check")
		}
	}
	if e = s.files("candidate", b, true); e != nil {
		t.Fatal(e)
	}
	if e = s.files("candidate", b, false); e != nil {
		t.Fatal(e)
	}
	if e = s.Symlink("../main.go", "candidate/public/other"); e != nil {
		t.Fatal(e)
	}
	if e = s.files("candidate", b, false); !errors.Is(e, domain.ErrCorrupt) {
		t.Fatal("link not rejected", e)
	}
	if e = s.Remove("candidate/public/other"); e != nil {
		t.Fatal(e)
	}
	if e = s.Chmod("candidate/internal/catalogkit", 0755); e != nil {
		t.Fatal(e)
	}
	if e = s.files("candidate", b, false); !errors.Is(e, domain.ErrCorrupt) {
		t.Fatal("public directory accepted", e)
	}
}

func TestCatalogRefusesUnknownClaimAndIdenticalThreads(t *testing.T) {
	root, e := openState(filepath.Join(t.TempDir(), "cat"), true)
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	s := catalogState{state: state{Root: root}, prior: Checkpoint{Spec: Turn{Thread: domain.Key("prior")}, Development: &Turn{Turn: domain.Key("prior")}}}
	if s.distinct(Turn{Thread: domain.Key("prior"), Turn: domain.Key("new")}) || s.distinct(Turn{Thread: domain.Key("new"), Turn: domain.Key("prior")}) {
		t.Fatal("accepted session reuse")
	}
	if e = s.save("spec.started", map[string]any{"Input": domain.Key("x"), "Started": time.Now().UTC()}); e != nil {
		t.Fatal(e)
	}
	if _, e = s.checkRecord("spec", domain.Key("x")); !errors.Is(e, domain.ErrUnknown) {
		t.Fatal(e)
	}
	if _, _, e = s.measuredTurn(t.Context(), forbidCatalogWorker{t}, agent.Request{}, time.Now(), nil); !errors.Is(e, domain.ErrDenied) {
		t.Fatal("unscoped worker", e)
	}
}
