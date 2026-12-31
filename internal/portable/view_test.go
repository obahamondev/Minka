package portable

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
)

func stateOf(t *testing.T, v Observation, id string) string {
	t.Helper()
	for _, c := range v.Checks {
		if c.ID == id {
			return c.State
		}
	}
	t.Fatalf("missing check %s", id)
	return ""
}

func TestDiagnosticView(t *testing.T) {
	linux := Report{Stage: "macos-required"}.DiagnosticView("es")
	if stateOf(t, linux, "platform") != "blocked" || stateOf(t, linux, "executable") != "not_checked" {
		t.Fatal("unsupported OS is not a signature failure")
	}
	r := Report{Stage: "account/read", Signed: true, Canaries: true, CLI: "private-digest", ProfileSource: "private-directory"}
	r.App.Initialized = true
	r.App.Models = []string{"private-model"}
	r.App.AccountBinding = "private-binding"
	r.App.Blocked = "signed_out"
	v := r.DiagnosticView("es")
	b, e := json.Marshal(v)
	if e != nil || strings.Contains(string(b), "private") || v.Tokens != nil || v.SettledUSD != nil || v.EstimatedUSD != nil ||
		stateOf(t, v, "identity") != "blocked" || stateOf(t, v, "allowance") != "not_checked" || !strings.Contains(v.Next, "sesión") {
		t.Fatal("leaked private metadata or invented usage")
	}
	r.App.ChatGPT = true
	r.Stage = "account/rateLimits/read"
	r.App.Blocked = "allowance_unknown"
	if stateOf(t, r.DiagnosticView("en"), "allowance") != "unknown" {
		t.Fatal("unknown usage misreported")
	}
	r.App.Blocked = "allowance_denied"
	if stateOf(t, r.DiagnosticView("en"), "allowance") != "blocked" {
		t.Fatal("denied usage misreported")
	}
	r.Stage = "catalog-only"
	r.App.IncludedUsage = true
	r.App.Blocked = ""
	v = r.DiagnosticView("en")
	if v.Status != "catalog_only" || stateOf(t, v, "model") != "not_checked" || stateOf(t, v, "thread") != "not_checked" || v.Proof != "" {
		t.Fatal("inventory must not imply a turn or a selected model")
	}
	r.App.Blocked = "account_changed"
	v = r.DiagnosticView("en")
	if v.Status != "blocked" || stateOf(t, v, "allowance") != "unknown" || stateOf(t, v, "identity") != "blocked" {
		t.Fatal("retained stale identity")
	}
}

func TestStatusReadOnly(t *testing.T) {
	x, s := syntheticState(t)
	pin := s.req.Digest()
	if _, e := x.Status(domain.Key("other"), "es"); !errors.Is(e, domain.ErrStale) {
		t.Fatal("accepted a different request")
	}
	v, e := x.Status(pin, "en")
	if e != nil || v.Status != "prepared" || v.Tokens != nil || stateOf(t, v, "build") != "not_checked" {
		t.Fatal(v.Status, e)
	}
	if _, e = s.Lstat("spec.started"); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("read-only query created a claim")
	}
	spec := savedAnswer(t, s, "spec", pin, narrative, time.Now().UTC().Add(-time.Minute))
	cp, _, e := x.Step(t.Context(), pin, "spec")
	if e != nil {
		t.Fatal(e)
	}
	v, e = x.Status(pin, "es")
	if e != nil || v.Deadline == nil || !v.Deadline.Equal(spec.Proof.Started.Add(30*time.Minute)) ||
		v.Manifest != cp.Manifest || v.Status != "waiting_for_review" || stateOf(t, v, "review") != "waiting" || v.Tokens == nil || *v.Tokens != spec.Proof.Tokens {
		t.Fatal(v.Status, e)
	}
	exp, e := x.Approve(pin, cp.Subject, cp.Manifest, "private-review")
	if e != nil {
		t.Fatal(e)
	}
	v, e = x.Status(pin, "en")
	if e != nil || v.Status != "approved" || v.Deadline == nil || !v.Deadline.Equal(exp) {
		t.Fatal(v.Status, e)
	}
	if e = s.write("implement.started", []byte("interrupted")); e != nil {
		t.Fatal(e)
	}
	v, e = x.Status(pin, "en")
	if e != nil || v.Status != "reconcile" || stateOf(t, v, "spec") != "recorded" || stateOf(t, v, "implement") != "unknown" ||
		v.Tokens == nil || *v.Tokens != spec.Proof.Tokens || v.Proof != "" || v.Commit != "" {
		t.Fatal(v.Status, e)
	}
	if _, e = s.Lstat("implement.json"); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("unexpected recovery write")
	}
	b, e := json.Marshal(v)
	for _, private := range []string{s.req.Salt, s.req.Account, s.req.Digest(), spec.Proof.Thread, spec.Proof.Turn, narrative.Summary, "private-review"} {
		if e != nil || strings.Contains(string(b), private) {
			t.Fatal("private data in observation")
		}
	}
}

func TestExpiredReviewIsNeverActionable(t *testing.T) {
	x, s := syntheticState(t)
	pin := s.req.Digest()
	old := time.Now().UTC().Add(-time.Hour)
	rec := savedAnswer(t, s, "spec", pin, narrative, old)
	cp, _, err := x.Step(t.Context(), pin, "spec")
	if err != nil {
		t.Fatal(err)
	}
	v, err := x.Status(pin, "es")
	if err != nil || v.Status != "window_expired" || v.Deadline == nil || !v.Deadline.Equal(old.Add(30*time.Minute)) ||
		v.Tokens == nil || *v.Tokens != rec.Proof.Tokens || stateOf(t, v, "review") != "expired" || stateOf(t, v, "implement") != "not_observed" {
		t.Fatal("expired review still actionable", err)
	}
	if _, err = x.Approve(pin, cp.Subject, cp.Manifest, "late-review"); !errors.Is(err, domain.ErrStale) {
		t.Fatal("accepted after expiry", err)
	}
	if _, err = s.Lstat("approval.json"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unexpected decision")
	}
}
