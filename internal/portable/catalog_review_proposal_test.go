package portable

// Executable review criteria ONLY. This file is excluded from every operator
// binary. No command, credential, worker, migration, on-disk extension or
// approval writer. All callers are tests with synthetic observations.
import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/catalogcheck"
	"github.com/obahamondev/Minka/internal/catalogspec"
	"github.com/obahamondev/Minka/internal/catalogwork"
	"github.com/obahamondev/Minka/internal/domain"
)

// Inputs to a hypothetical, independently authorized handoff. Version 1's
// immutable request includes the parent pilot proof, test and policy digests.
// Scope is obtained from the authenticated tenant, never a caller's role bit.
type reviewBasis struct {
	Workspace, Project, Binding              string
	Original                                 catalogRequest
	Spec                                     Turn
	Manifest                                 string
	Previous                                 decision
	Controller, Handoff, Requester, Reviewer string
	ValidFrom, ValidUntil                    time.Time
}

func (b reviewBasis) root() string { return domain.Key("proposal.cat18.boundary", b) }

// Each record refers to the previous protected head. Generation counts
// reviews, not technical designs. A second extension is out of scope.
type reviewObservation struct {
	Generation                                           int
	Kind, Actor, ID, Previous, Subject, Manifest, Reason string
	At                                                   time.Time
}

func (e reviewObservation) head() string { return domain.Key("proposal.cat18.observation", e) }

type reviewView struct {
	NextSubject string
	Deadline    time.Time
	Remaining   int64
	Decision    string
}

// Compare the original pins with independently held observations, including
// the expected latest head. A plain digest from the submitted document cannot
// establish authority or detect truncation by itself.
func proposedView(b reviewBasis, original, protectedHead string, history []reviewObservation, now time.Time, phase string) (reviewView, bool) {
	var zero reviewView
	if b.root() != original || !b.Original.valid() || !domain.Digest(b.Binding) || !domain.Digest(b.Manifest) ||
		!domain.Digest(b.Handoff) || !domain.SHA(b.Controller) || b.Controller == b.Original.Base ||
		b.Workspace == "" || b.Project == "" || b.Requester == "" || b.Reviewer == "" || b.Requester == b.Reviewer ||
		phase != "no-development-claim" || b.Spec.Role != "spec" || b.Spec.Input != b.Original.digest() ||
		b.Spec.Tokens < 1 || b.Spec.Tokens >= MaxTokens || b.Spec.Started.IsZero() ||
		b.Spec.Completed.Before(b.Spec.Started) || b.ValidFrom.Before(b.Spec.Started.Add(30*time.Minute)) ||
		!b.ValidUntil.After(now) || now.Before(b.ValidFrom) || len(history) < 1 || len(history) > 2 {
		return zero, false
	}
	old := (catalogState{request: b.Original}).approvalPin(record{Proof: b.Spec}, b.Manifest)
	if d := b.Previous; d != (decision{}) {
		if !domain.Digest(d.ID) || d.Subject != old || d.Manifest != b.Manifest || d.Recorded.Before(b.Spec.Completed) ||
			!d.Expires.Equal(expiry(record{Proof: b.Spec}, d.Recorded)) || !d.Expires.After(d.Recorded) || now.Before(d.Expires) {
			return zero, false
		}
	}
	v := reviewView{Remaining: MaxTokens - b.Spec.Tokens}
	first := history[0]
	if first.Generation != 2 || first.Kind != "request" || first.Subject != old || first.Manifest != b.Manifest ||
		first.Previous != original || first.Actor != b.Requester || !domain.Digest(first.Reason) ||
		!domain.Digest(first.ID) || first.ID == b.Previous.ID || first.ID == b.Handoff ||
		first.At.Before(b.ValidFrom) || first.At.Before(b.Spec.Completed) || first.At.After(now) {
		return zero, false
	}
	v.Deadline = first.At.Add(30 * time.Minute)
	if b.ValidUntil.Before(v.Deadline) {
		v.Deadline = b.ValidUntil
	}
	v.NextSubject = domain.Key("proposal.cat18.review", original, first.head(), v.Deadline, v.Remaining)
	if len(history) == 2 {
		a := history[1]
		if a.Generation != 2 || a.Kind != "accept" || a.Previous != first.head() || a.Subject != v.NextSubject ||
			a.Manifest != b.Manifest || a.Actor != b.Reviewer || !domain.Digest(a.ID) ||
			a.ID == first.ID || a.ID == b.Previous.ID || a.ID == b.Handoff || a.Reason != "" ||
			a.At.Before(first.At) || a.At.After(now) || !a.At.Before(v.Deadline) {
			return zero, false
		}
		if limit := a.At.Add(15 * time.Minute); limit.Before(v.Deadline) {
			v.Deadline = limit
		}
		v.Decision = a.ID
	}
	if !now.Before(v.Deadline) || history[len(history)-1].head() != protectedHead {
		return zero, false
	}
	return v, true
}

// Only a temporary SPEC projection is materialized. It has no admitted
// parent, authority, credentials or executable candidate.
func TestCatalogProposal(t *testing.T) {
	t.Helper()
	r := catalogRequest{Base: strings.Repeat("c", 40), Ticket: catalogspec.TicketHash, Policy: catalogwork.Policy(),
		Model: catalogwork.Model, Tests: catalogcheck.ContractDigest(), Proof: domain.Key("example only"),
		Pilot: PilotGate{Request: domain.Key("synthetic request"), Manifest: domain.Key("example review"),
			SHA: strings.Repeat("d", 40), Run: 1, Attempt: 1}}
	path := filepath.Join(t.TempDir(), "projection")
	root, err := openState(path, true)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	s := catalogState{state: state{Root: root}, request: r, prior: Checkpoint{Development: &Turn{Thread: domain.Key("other")}}}
	start := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	answer := map[string]string{"Summary": "A signed-in owner stores items and text files.",
		"Outcome":     "An owner can find each private item after a reload.",
		"Decision":    "Host the interface and handler on the same origin.",
		"Alternative": "An external API needs cross-origin safeguards."}
	rec := savedAnswer(t, s.state, "spec", r.digest(), answer, start)
	files, err := s.renderReview(rec.Answer)
	if err != nil || len(files) != 11 || s.files("review", files, true) != nil {
		t.Fatal("synthetic projection", err)
	}
	checked, m, err := s.reviewCatalog()
	if err != nil || checked.Proof != rec.Proof || m != manifest(files) {
		t.Fatal("review integrity", err)
	}
	binding, err := bindCatalog(path, r.digest())
	if err != nil {
		t.Fatal(err)
	}
	b := reviewBasis{Workspace: "example", Project: "one", Binding: binding, Original: r, Spec: rec.Proof, Manifest: m,
		Controller: strings.Repeat("e", 40), Handoff: domain.Key("test-only handoff"), Requester: "requester", Reviewer: "reviewer",
		ValidFrom: start.Add(time.Hour), ValidUntil: start.Add(2 * time.Hour)}
	first := reviewObservation{Generation: 2, Kind: "request", Actor: b.Requester, ID: domain.Key("example request"),
		Previous: b.root(), Subject: s.approvalPin(rec, m), Manifest: m, Reason: domain.Key("missed review"), At: b.ValidFrom}
	for _, c := range []struct {
		name string
		run  func(*testing.T, reviewBasis, []reviewObservation)
	}{
		{"ExpiredScope", checkExpiredScope},
		{"ExpiryAndInvalidation", checkExpiryAndInvalidation},
		{"IsolationAndRestart", checkIsolationAndRestart},
		{"ConcurrentReview", checkConcurrentReview},
	} {
		t.Run(c.name, func(t *testing.T) { c.run(t, b, []reviewObservation{first}) })
	}
}

func checkExpiredScope(t *testing.T, b reviewBasis, h []reviewObservation) {
	for _, mutate := range []func(*reviewBasis){
		func(x *reviewBasis) { x.ValidFrom = x.Spec.Started.Add(29 * time.Minute) },
		func(x *reviewBasis) { x.Spec.Tokens = MaxTokens },
		func(x *reviewBasis) { x.Handoff = "" },
		func(x *reviewBasis) { x.ValidUntil = x.ValidFrom },
		func(x *reviewBasis) { x.Controller = x.Original.Base },
		func(x *reviewBasis) { x.Reviewer = x.Requester },
	} {
		altered, first := b, h[0]
		mutate(&altered)
		first.Previous = altered.root()
		first.At = altered.ValidFrom
		if _, ok := proposedView(altered, altered.root(), first.head(), []reviewObservation{first}, first.At, "no-development-claim"); ok {
			t.Fatal("ineligible handoff")
		}
	}
	for _, mutate := range []func(*reviewObservation){
		func(x *reviewObservation) { x.Reason = "" },
		func(x *reviewObservation) { x.Actor = b.Reviewer },
		func(x *reviewObservation) { x.At = x.At.Add(-1) },
		func(x *reviewObservation) { x.Subject = domain.Key("other ticket") },
		func(x *reviewObservation) { x.Manifest = domain.Key("other bundle") },
		func(x *reviewObservation) { x.Generation++ },
		func(x *reviewObservation) { x.ID = b.Handoff },
	} {
		first := h[0]
		mutate(&first)
		if _, ok := proposedView(b, b.root(), first.head(), []reviewObservation{first}, b.ValidFrom, "no-development-claim"); ok {
			t.Fatal("ineligible request")
		}
	}
	b.ValidUntil = b.ValidFrom.Add(2 * time.Minute)
	h[0].Previous = b.root()
	mixed := observedDecision(t, b, h, time.Minute)
	v, ok := proposedView(b, b.root(), mixed[1].head(), mixed, mixed[1].At, "no-development-claim")
	if !ok || !v.Deadline.Equal(b.ValidUntil) {
		t.Fatal("handoff deadline ignored")
	}
}

func observedDecision(t *testing.T, b reviewBasis, h []reviewObservation, delay time.Duration) []reviewObservation {
	t.Helper()
	v, ok := proposedView(b, b.root(), h[0].head(), h, h[0].At, "no-development-claim")
	if !ok || v.Decision != "" || v.NextSubject == h[0].Subject || v.Remaining != MaxTokens-b.Spec.Tokens {
		t.Fatal("renewal granted authority or replenished spend")
	}
	return []reviewObservation{h[0], {Generation: 2, Kind: "accept", Actor: b.Reviewer, ID: domain.Key("example separate human decision"),
		Previous: h[0].head(), Subject: v.NextSubject, Manifest: b.Manifest, At: h[0].At.Add(delay)}}
}

func checkExpiryAndInvalidation(t *testing.T, b reviewBasis, h []reviewObservation) {
	for _, delay := range []time.Duration{time.Minute, 29 * time.Minute} {
		events := observedDecision(t, b, h, delay)
		deadline := events[1].At.Add(15 * time.Minute)
		if delay > 15*time.Minute {
			deadline = b.ValidFrom.Add(30 * time.Minute)
		}
		head := events[1].head()
		v, ok := proposedView(b, b.root(), head, events, deadline.Add(-time.Nanosecond), "no-development-claim")
		if !ok || v.Decision != events[1].ID || !v.Deadline.Equal(deadline) {
			t.Fatal("last valid instant")
		}
		for _, now := range []time.Time{deadline, deadline.Add(time.Second), events[1].At.Add(-1)} {
			if _, ok := proposedView(b, b.root(), head, events, now, "no-development-claim"); ok {
				t.Fatal("invalid time", now)
			}
		}
	}
	if _, ok := proposedView(b, b.root(), h[0].head(), h, h[0].At.Add(30*time.Minute), "no-development-claim"); ok {
		t.Fatal("unanswered request survived expiry")
	}
	oldTime := b.Spec.Completed.Add(time.Minute)
	b.Previous = decision{ID: domain.Key("spent decision"), Subject: h[0].Subject, Manifest: b.Manifest, Recorded: oldTime, Expires: expiry(record{Proof: b.Spec}, oldTime)}
	h[0].Previous = b.root()
	events := observedDecision(t, b, h, time.Minute)
	if _, ok := proposedView(b, b.root(), events[1].head(), events, events[1].At, "no-development-claim"); !ok {
		t.Fatal("independent review")
	}
	for _, m := range []func(*reviewObservation){
		func(a *reviewObservation) { a.Subject = h[0].Subject },
		func(a *reviewObservation) { a.ID = b.Previous.ID },
		func(a *reviewObservation) { a.Actor = b.Requester },
		func(a *reviewObservation) { a.Manifest = domain.Key("edited") },
		func(a *reviewObservation) { a.Generation-- },
		func(a *reviewObservation) { a.Generation++ },
		func(a *reviewObservation) { a.At = h[0].At.Add(30 * time.Minute) },
		func(a *reviewObservation) { a.ID = h[0].ID },
		func(a *reviewObservation) { a.Previous = b.root() },
		func(a *reviewObservation) { a.Kind = "reject" },
	} {
		bad := events[1]
		m(&bad)
		if _, ok := proposedView(b, b.root(), bad.head(), []reviewObservation{h[0], bad}, events[1].At.Add(time.Minute), "no-development-claim"); ok {
			t.Fatal("stale or unauthorized action")
		}
	}
}

func checkIsolationAndRestart(t *testing.T, b reviewBasis, h []reviewObservation) {
	events := observedDecision(t, b, h, time.Minute)
	now := events[1].At
	head := events[1].head()
	for _, phase := range []string{"", "claimed", "unknown", "completed", "candidate", "rejected", "revoked", "out-of-budget"} {
		if _, ok := proposedView(b, b.root(), head, events, now, phase); ok {
			t.Fatal("restarted work", phase)
		}
	}
	for _, m := range []func(*reviewBasis){
		func(c *reviewBasis) { c.Project = "different" }, func(c *reviewBasis) { c.Workspace = "different" },
		func(c *reviewBasis) { c.Spec.Tokens++ }, func(c *reviewBasis) { c.Binding = domain.Key("other root") },
		func(c *reviewBasis) { c.Controller = c.Original.Base }, func(c *reviewBasis) { c.Handoff = domain.Key("changed") },
		func(c *reviewBasis) { c.Original.Pilot.Attempt++ }, func(c *reviewBasis) { c.Original.Proof = domain.Key("receipt") },
		func(c *reviewBasis) { c.Original.Policy = domain.Key("policy") }, func(c *reviewBasis) { c.Original.Tests = domain.Key("tests") },
		func(c *reviewBasis) { c.Manifest = domain.Key("swapped") }, func(c *reviewBasis) { c.Reviewer = "revoked" },
	} {
		changed := b
		m(&changed)
		if _, ok := proposedView(changed, b.root(), head, events, now, "no-development-claim"); ok {
			t.Fatal("scope change")
		}
	}
	data, err := json.Marshal(events)
	if err != nil {
		t.Fatal(err)
	}
	var replay []reviewObservation
	if domain.Strict(data, &replay) != nil {
		t.Fatal("cannot read test observation")
	}
	first, ok := proposedView(b, b.root(), head, events, now, "no-development-claim")
	recovered, restored := proposedView(b, b.root(), head, replay, now, "no-development-claim")
	if !ok || !restored || first != recovered {
		t.Fatal("restart changed decision or deadline")
	}
	replay[1].At = replay[1].At.Add(-time.Second)
	for _, damaged := range [][]reviewObservation{nil, events[:1], replay, {events[0], events[1], events[1]}, {events[1], events[0]}} {
		if _, ok := proposedView(b, b.root(), head, damaged, now, "no-development-claim"); ok {
			t.Fatal("alteration, truncation or replay")
		}
	}
	if domain.Strict(bytes.TrimSuffix(data, []byte("]")), &replay) == nil {
		t.Fatal("truncated record decoded")
	}
}

func checkConcurrentReview(t *testing.T, b reviewBasis, h []reviewObservation) {
	// Model the required single conditional append, not filesystem durability.
	var current atomic.Pointer[reviewObservation]
	current.Store(&h[0])
	var wins atomic.Int32
	start := make(chan struct{})
	var group sync.WaitGroup
	base := observedDecision(t, b, h, time.Minute)[1]
	for i := 0; i < 16; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			<-start
			e := base
			e.ID = domain.Key("independent choice", i)
			if _, ok := proposedView(b, b.root(), e.head(), []reviewObservation{h[0], e}, e.At, "no-development-claim"); !ok {
				t.Error("rejected eligible observation")
				return
			}
			if current.CompareAndSwap(&h[0], &e) {
				wins.Add(1)
			}
		}()
	}
	close(start)
	group.Wait()
	if wins.Load() != 1 || current.Load() == &h[0] {
		t.Fatal("non-unique decision")
	}
}
