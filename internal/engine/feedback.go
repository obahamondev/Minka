package engine

import (
	"context"
	"slices"

	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/phase"
	"github.com/obahamondev/Minka/internal/store"
)

// Feedback is the only projection of failed attempts that enters a fresh
// implementation turn. It carries no logs, tool arguments or session history.
type Feedback struct {
	Node, SHA, Diff, Manifest string
	Failures                  []CaseResult    `json:",omitempty"`
	Findings                  []phase.Finding `json:",omitempty"`
}
type attemptReader interface {
	Attempts(context.Context, string) ([]store.Attempt, error)
}

func (a *AgentExecutor) feedback(ctx context.Context, s *Step) (Feedback, error) {
	r := s.Run
	zero := Feedback{}
	reader, ok := a.DB.(attemptReader)
	if !ok || a.Objects == nil || !domain.Digest(r.Findings) || s.Node.ID != "implement" || r.Usage.Rework < 1 {
		return zero, domain.ErrDenied
	}
	history, e := reader.Attempts(ctx, r.ID)
	if e != nil {
		return zero, e
	}
	if int64(len(history)) != s.Epoch || s.Epoch < 2 {
		return zero, domain.ErrStale
	}
	idx := len(history) - 2
	for idx >= 0 && history[idx].Node == "implement" && history[idx].State == "expired" && history[idx].Input == s.Input && !history[idx].TurnObserved {
		idx--
	}
	if idx < 0 {
		return zero, domain.ErrStale
	}
	previous := history[idx]
	if previous.State != "failed" || previous.Manifest != r.Findings || !slices.Contains([]string{"review", "qa_execute"}, previous.Node) {
		return zero, domain.ErrStale
	}
	attempts := map[string]store.Attempt{}
	for i := idx; i >= 0; i-- {
		v := history[i]
		if _, seen := attempts[v.Node]; !seen {
			attempts[v.Node] = v
		}
		if v.Node == "implement" {
			break
		}
	}
	candidate, qaPlan, qa := attempts["implement"], attempts["qa_plan"], attempts["qa_execute"]
	if candidate.State != "succeeded" || qaPlan.State != "succeeded" || candidate.Epoch >= qaPlan.Epoch || qaPlan.Epoch >= qa.Epoch || previous.Node == "review" && qa.State != "succeeded" {
		return zero, domain.ErrCorrupt
	}
	read := func(v store.Attempt) (artifacts.Bundle, error) {
		return v.Read(ctx, r, a.Objects)
	}
	b, e := read(candidate)
	if e != nil {
		return zero, e
	}
	var c CandidateEvidence
	var criteria []phase.Criterion
	if b.Decode("candidate.json", &c) != nil || c.Diff != domain.Hash(b["candidate.patch"]) || len(b["candidate.patch"]) == 0 || s.Inputs["spec"].Decode("acceptance.json", &criteria) != nil {
		return zero, domain.ErrCorrupt
	}
	plan, e := read(qaPlan)
	if e != nil {
		return zero, e
	}
	var declared []phase.Criterion
	if plan.Decode("qa_plan.json", &declared) != nil || !slices.Equal(criteria, declared) {
		return zero, domain.ErrCorrupt
	}
	req, e := requestQA(r, store.Record{Epoch: qa.Epoch, Input: qa.Input}, qaPlan.Manifest, c, criteria, a.Policy.RunnerDigest)
	if e != nil {
		return zero, e
	}
	checks, e := read(qa)
	if e != nil {
		return zero, e
	}
	out := Feedback{Node: previous.Node, SHA: c.Head, Diff: c.Diff, Manifest: r.Findings}
	if previous.Node == "qa_execute" {
		result, err := checkedQA(req, checks, "rework")
		if err != nil {
			return zero, err
		}
		for _, row := range result.Cases {
			if row.Status == "failed" {
				out.Failures = append(out.Failures, row)
			}
		}
		return out, nil
	}
	if _, e = checkedQA(req, checks, "ok"); e != nil {
		return zero, e
	}
	b, e = read(previous)
	if e != nil {
		return zero, e
	}
	var review phase.Review
	if b.Decode("review.json", &review) != nil || review.Verdict != "changes_requested" || review.Validate(c.Head, qa.Manifest) != nil {
		return zero, domain.ErrCorrupt
	}
	if e = checkFindings(review, c, criteria); e != nil {
		return zero, e
	}
	out.Findings = review.Findings
	return out, nil
}
func checkFindings(r phase.Review, c CandidateEvidence, criteria []phase.Criterion) error {
	for _, f := range r.Findings {
		if _, ok := c.Files[f.Path]; !ok || !slices.ContainsFunc(criteria, func(v phase.Criterion) bool { return v.ID == f.Criterion }) {
			return domain.ErrDenied
		}
	}
	return nil
}
