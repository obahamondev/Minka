package guidance

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/obahamondev/Minka"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/workflow"
)

var sample = Scope{"local", "demo", "SAMPLE-17", 1}

func TestSafeChangePlan(t *testing.T) {
	w, err := workflow.Parse(minka.DeliveryWorkflow())
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		input Request
		kind  string
	}{
		{Request{Message: "What is the current requirement?"}, Clarification},
		{Request{Message: "Make this faster"}, NeedsInput},
		{Request{Message: "Add a check", After: []string{"GET returns 200"}}, NeedsInput},
	} {
		p, e := Plan(sample, tc.input, w)
		if e != nil || p.Kind != tc.kind || len(p.Affected) > 0 || p.Kind == NeedsInput && len(p.Questions) != 1 {
			t.Fatalf("%+v %v", p, e)
		}
	}
	req := Request{Message: "Update readiness", Justification: "New route", Before: []string{"old", "keep"}, After: []string{"keep", "new"}, RestartNode: "build"}
	p, e := Plan(sample, req, w)
	if e != nil || p.Kind != Change || !p.RequiresApproval || p.RestartNode != "spec" ||
		!slices.Equal(p.Gates, []string{"spec_gate", "ci_merge_gate", "promotion_gate"}) ||
		!slices.Equal(p.Added, []string{"new"}) || !slices.Equal(p.Removed, []string{"old"}) ||
		p.Affected[0] != "spec" || p.Affected[len(p.Affected)-1] != "promotion_gate" || p.ETA != nil || p.AdditionalTokens != nil || p.AdditionalUSDMicros != nil || p.LostSeconds != nil {
		t.Fatalf("%+v %v", p, e)
	}
	again, _ := Plan(sample, req, w)
	other := sample
	other.Revision++
	changed, _ := Plan(other, req, w)
	req.Justification = "Different reason"
	edited, _ := Plan(sample, req, w)
	if again.Digest != p.Digest || changed.Digest == p.Digest || edited.Digest == p.Digest {
		t.Fatal("proposal identity")
	}
	for _, bad := range []Request{
		{Message: "Try staging", RestartNode: "promotion_gate"},
		{Message: "Try staging", RestartNode: "production"},
		{Message: "Try staging", RestartNode: "nonexistent"},
		{Message: "Remove checks", After: []string{}},
		{Message: "Change", After: []string{"duplicate", "duplicate"}},
		{Message: "Change", After: []string{"token=" + strings.Repeat("a", 10)}},
	} {
		if _, e := Plan(sample, bad, w); e == nil {
			t.Fatal("accepted unsafe input")
		}
	}

	pilot, err := workflow.Parse(minka.PilotWorkflow())
	if err != nil {
		t.Fatal(err)
	}
	q, err := Plan(sample, Request{Message: "Rebuild", RestartNode: "local_build", Justification: "Compiler change"}, pilot)
	if err != nil || !slices.Equal(q.Affected, []string{"local_build", "qa_plan", "qa_execute"}) || q.WorkflowDigest == p.WorkflowDigest {
		t.Fatalf("%+v %v", q, err)
	}
}

func TestImpactExcludesUnrelatedPaths(t *testing.T) {
	off := false
	nodes := []workflow.Node{{ID: "spec"}, {ID: "worker", Needs: []string{"spec"}}, {ID: "docs", Needs: []string{"spec"}}, {ID: "join", Needs: []string{"worker", "docs"}}, {ID: "off", Needs: []string{"join"}, Enabled: &off}}
	got, _ := impact(nodes, "worker")
	if !slices.Equal(got, []string{"worker", "join"}) {
		t.Fatal(got)
	}
}

func TestScopedSummary(t *testing.T) {
	tokens := int64(132)
	event := Event{Seq: 7, Kind: "turn.completed", Phase: "spec", State: "succeeded", Usage: &Usage{Source: "provider", Tokens: &tokens}, ETA: &Range{10, 20, "project_history"}}
	gate := Event{Seq: 12, Kind: "input.requested", Phase: "spec", State: "waiting", Blocker: "spec_gate", Next: "review_spec", Evidence: domain.Key("synthetic.spec"), Usage: event.Usage}
	s, e := Summarize(sample, []Event{gate, event, gate})
	if e != nil || s.Sequence != 12 || len(s.Phases) != 1 || s.Latest.Next != "review_spec" || s.Latest.Evidence != gate.Evidence || !slices.Equal(s.EventIDs, []int64{7, 12}) ||
		s.Usage == nil || *s.Usage.Tokens != 132 || s.Usage.SettledMicros != nil || s.ETA != nil {
		t.Fatalf("%+v %v", s, e)
	}
	other := sample
	other.Workspace = "other"
	again, _ := Summarize(sample, []Event{event, gate})
	cross, _ := Summarize(other, []Event{event, gate})
	if s.CacheKey != again.CacheKey || cross.CacheKey == s.CacheKey {
		t.Fatal("cache scope or replay")
	}
	tokens = 165
	revised, _ := Summarize(sample, []Event{event, gate})
	if *s.Usage.Tokens != 132 || revised.CacheKey == s.CacheKey {
		t.Fatal("projection mutated")
	}
	if _, e = Summarize(sample, []Event{event, {Seq: 7, Kind: "other", Phase: "spec", State: "failed"}}); !errors.Is(e, domain.ErrConflict) {
		t.Fatal(e)
	}
	gate.Origin = &other
	if _, e = Summarize(sample, []Event{gate}); !errors.Is(e, domain.ErrDenied) {
		t.Fatal(e)
	}
	if _, e = Summarize(sample, make([]Event, MaxEvents+1)); !errors.Is(e, domain.ErrBudget) {
		t.Fatal(e)
	}
	gate.Origin = nil
	gate.Evidence = "https://example.invalid/raw"
	if _, e = Summarize(sample, []Event{gate}); !errors.Is(e, domain.ErrInvalid) {
		t.Fatal("raw evidence")
	}
	event.Kind = "unfiltered message"
	if _, e = Summarize(sample, []Event{event}); e == nil {
		t.Fatal("free text")
	}
	empty, e := Summarize(sample, nil)
	if e != nil || empty.Latest != nil || empty.Usage != nil || empty.ETA != nil || len(empty.EventIDs) != 0 {
		t.Fatal("invented progress")
	}
}

func TestAdvisoryBoundaries(t *testing.T) {
	w, _ := workflow.Parse(minka.DeliveryWorkflow())
	p, _ := Plan(sample, Request{Message: "Please clarify?"}, w)
	s, _ := Summarize(sample, []Event{{Seq: 4, Phase: "spec", Kind: "question", State: "waiting"}})
	r := Reservation{Grant: domain.Key("reserved"), Model: "bounded", Tokens: 100, Deadline: time.Now().Add(10 * time.Second)}
	var absent *Advisor
	if _, ok := absent.Guide(p, r); ok {
		t.Fatal("nil advisor")
	}
	advisor := NewAdvisor()
	advisor.Guide(p, Reservation{})
	advisor.Guide(p, r)
	advisor.Guide(p, r)
	advisor.Highlights(s, r)
	if len(advisor.Jobs()) != 2 {
		t.Fatal("duplicate or unreserved job")
	}
	first := <-advisor.Jobs()
	data, _ := json.Marshal(first)
	if first.Role != "scope_guardian" || strings.Contains(string(data), "Please clarify") {
		t.Fatal("job material")
	}
	if e := advisor.Complete(first, Hint{Option: "approve"}); !errors.Is(e, domain.ErrDenied) {
		t.Fatal(e)
	}
	var restored Job
	if err := json.Unmarshal(data, &restored); err != nil {
		t.Fatal(err)
	}
	if e := advisor.Complete(restored, Hint{Option: p.Alternatives[0]}); e != nil {
		t.Fatal(e)
	}
	second := <-advisor.Jobs()
	stale := second
	stale.Scope.Ticket = "another"
	if e := advisor.Complete(stale, Hint{EventIDs: []int64{4}}); !errors.Is(e, domain.ErrStale) {
		t.Fatal(e)
	}
	if e := advisor.Complete(second, Hint{EventIDs: []int64{9}}); !errors.Is(e, domain.ErrDenied) {
		t.Fatal(e)
	}
	if e := advisor.Complete(second, Hint{EventIDs: []int64{4}}); e != nil {
		t.Fatal(e)
	}
	if v, ok := advisor.Highlights(s, r); !ok || !slices.Equal(v.EventIDs, []int64{4}) || len(advisor.Jobs()) != 0 {
		t.Fatal("missing cached hint")
	}
}
