package portable

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/agent"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/pilot"
)

func savedAnswer(t *testing.T, s state, role, input string, v any, start time.Time) record {
	t.Helper()
	b, e := json.Marshal(v)
	if e != nil {
		t.Fatal(e)
	}
	rec := record{Turn{Role: role, Input: input, Thread: domain.Key("synthetic thread", role), Turn: domain.Key("synthetic turn", role), Server: domain.Key("test"), Output: agent.AnswerDigest(b), Tokens: 7, Started: start, Completed: start}, b}
	if s.save(role+".started", struct {
		Input   string
		Started time.Time
	}{input, start}) != nil || s.save(role+".json", rec) != nil {
		t.Fatal("save")
	}
	return rec
}

func syntheticState(t *testing.T) (Run, state) {
	t.Helper()
	data, e := os.ReadFile("../../testdata/model-pilot.json")
	if e != nil {
		t.Fatal(e)
	}
	c, e := loadContract(data)
	if e != nil {
		t.Fatal(e)
	}
	for name, want := range map[string][]byte{"main_test.go": c.tests, "go.mod": []byte(pilot.Module)} {
		got, e := os.ReadFile("../../pilots/PILOT-42/" + name)
		if e != nil || !bytes.Equal(got, want) {
			t.Fatalf("contract drift in %s", name)
		}
	}
	r := Request{Basis: Basis, Base: strings.Repeat("a", 40), Ticket: TicketHash, Tests: domain.Hash(c.tests), Policy: policyDigest(), Model: "synthetic", CLI: domain.Key("test"), Salt: domain.Key("salt"), Account: domain.Key("operator")}
	x := Run{Ticket: data, State: filepath.Join(t.TempDir(), "state")}
	root, e := openState(x.State, true)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { root.Close() })
	s := state{root, c, r}
	if e = s.save("request.json", r); e != nil {
		t.Fatal(e)
	}
	return x, s
}

var narrative = Narrative{
	Summary: "Check the service at the loopback endpoint.", Actor: "Operator", Input: "An HTTP readiness request", Output: "A JSON signal, method error or missing route", Capability: "Check readiness", Purpose: "Handle a local probe",
	Decision: "Use the Go HTTP library", Alternative: "A separate proxy adds a process", Security: "Bind only to loopback", Availability: "Local process only", Exclusion: "No remote access", Rollout: "Verify in CI", Rollback: "Discard binary",
}

// These data live in t.TempDir only. They exercise the recovery path with
// no Worker and cannot be used as evidence of a live provider turn.
func TestPortableJournalAndApproval(t *testing.T) {
	x, s := syntheticState(t)
	pin := s.req.Digest()
	spec := savedAnswer(t, s, "spec", pin, narrative, time.Now().UTC().Add(-time.Minute))
	cp, report, e := x.Step(t.Context(), pin, "spec")
	if e != nil || report.Stage != "recovered-without-turn" || !domain.Digest(cp.Manifest) {
		t.Fatal(report.Stage, cp.Manifest, e)
	}
	if _, _, e = x.Step(t.Context(), pin, "implement"); !errors.Is(e, domain.ErrStale) {
		t.Fatal("missing approval", e)
	}
	if _, e = x.Approve(pin, cp.Subject, domain.Key("wrong"), "test"); e == nil {
		t.Fatal("stale manifest")
	}
	if _, e = x.Approve(pin, cp.Subject, cp.Manifest, "review-1"); e != nil {
		t.Fatal(e)
	}
	if _, e = x.Approve(pin, cp.Subject, cp.Manifest, "review-2"); !errors.Is(e, domain.ErrConflict) {
		t.Fatal("replay", e)
	}
	d, e := s.approval(spec, cp.Manifest)
	if e != nil {
		t.Fatal(e)
	}
	savedAnswer(t, s, "implement", domain.Key(pin, d), Source{testSource}, time.Now().UTC())
	got, _, e := x.Step(t.Context(), pin, "implement")
	if e != nil || got.Status != "waiting_for_independent_ci" || got.Tokens != 14 || got.CostUSD != nil || !domain.Digest(got.Candidate) {
		t.Fatal(got.Status, e)
	}
	if e = s.WriteFile("review/spec.md", []byte("changed"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = x.Inspect(pin); !errors.Is(e, domain.ErrCorrupt) {
		t.Fatal("tampered review", e)
	}
}
func TestNoImplicitRetryOrChangedTicket(t *testing.T) {
	x, s := syntheticState(t)
	pin := s.req.Digest()
	if e := s.write("spec.started", []byte("interrupted")); e != nil {
		t.Fatal(e)
	}
	if _, _, e := x.Step(t.Context(), pin, "spec"); !errors.Is(e, domain.ErrUnknown) {
		t.Fatal(e)
	}
	x.Ticket = append(x.Ticket, ' ')
	if _, e := x.Inspect(pin); !errors.Is(e, domain.ErrInvalid) {
		t.Fatal(e)
	}
}

const testSource = `package main
import "net/http"
func routes() http.Handler { return http.NewServeMux() }
func main(){ http.ListenAndServe("127.0.0.1:8080", routes()) }`

func TestCandidateShape(t *testing.T) {
	for _, s := range []string{
		strings.Replace(testSource, "127.0.0.1", "0.0.0.0", 1),
		strings.Replace(testSource, "net/http", "os/exec", 1),
		strings.Replace(testSource, "return http.", "http.Get(\"remote\"); return http.", 1),
		testSource + "\nfunc init(){}",
		"//go:generate foo\n" + testSource,
	} {
		b, _ := json.Marshal(Source{s})
		if _, e := candidate(b); e == nil {
			t.Fatal("accepted a forbidden candidate")
		}
	}
}

func TestMissingClaimNeverReopensTurn(t *testing.T) {
	for _, file := range []string{"spec.json", "review", "approval.json", "implement.started", "implement.json", "main.go", "candidate", "cat18.binding", "review-42-1.json", "portable-42-1.json", "catalog-42-1.json"} {
		t.Run(file, func(t *testing.T) {
			x, s := syntheticState(t)
			x.Worker = forbidCatalogWorker{t}
			if err := s.write(file, []byte("interrupted")); err != nil {
				t.Fatal(err)
			}
			if _, _, err := x.Step(t.Context(), s.req.Digest(), "spec"); !errors.Is(err, domain.ErrCorrupt) {
				t.Fatal(err)
			}
			if _, err := s.Lstat("spec.started"); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("new claim created")
			}
		})
	}
	x, s := syntheticState(t)
	x.Worker = forbidCatalogWorker{t}
	pin := s.req.Digest()
	savedAnswer(t, s, "spec", pin, narrative, time.Now().UTC().Add(-time.Minute))
	cp, _, e := x.Step(t.Context(), pin, "spec")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = x.Approve(pin, cp.Subject, cp.Manifest, "local-review"); e != nil {
		t.Fatal(e)
	}
	if e = s.write("implement.json", []byte("interrupted")); e != nil {
		t.Fatal(e)
	}
	if _, _, e = x.Step(t.Context(), pin, "implement"); !errors.Is(e, domain.ErrCorrupt) {
		t.Fatal(e)
	}
	if _, e = x.Status(pin, "en"); !errors.Is(e, domain.ErrCorrupt) {
		t.Fatal("inconsistent status", e)
	}
	if _, e = s.Lstat("implement.started"); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("second turn admitted")
	}
}
