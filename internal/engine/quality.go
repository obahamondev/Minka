package engine

import (
	"context"
	"slices"
	"unicode/utf8"

	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/phase"
	"github.com/obahamondev/Minka/internal/store"
)

// QualityRequest identifies protected, preconfigured checks. The runner
// obtains an isolated checkout by SHA and verifies its tree independently.
// No text from a ticket, agent or diff is a command.
type QualityRequest struct {
	Run, Policy, Runner, Spec, Plan, Head, Diff, Input string
	Epoch                                              int64
	Criteria                                           []phase.Criterion
}
type CaseResult struct {
	Criterion, Check, Status, Reason string
}
type QualityReport struct {
	Subject, SHA, CommandHash, LogDigest string
	Exit                                 int
	DurationMS                           int64
	Cases                                []CaseResult
	CoverageBasisPoints                  *int
}
type QualityRunner func(context.Context, QualityRequest) (QualityReport, []byte, error)

type Quality struct {
	RunnerDigest string
	Run          QualityRunner
	Next         Executor
}

func requestQA(r *store.Run, rec store.Record, plan string, c CandidateEvidence, criteria []phase.Criterion, runner string) (QualityRequest, error) {
	spec := r.Records["spec"].Output
	if !domain.Digest(runner) || !domain.Digest(spec) || !domain.Digest(plan) || !domain.Digest(rec.Input) || rec.Epoch <= 0 || !domain.SHA(c.Head) || c.Base != r.Profile.Base || c.Base == c.Head || !domain.Digest(c.Diff) || len(criteria) == 0 {
		return QualityRequest{}, domain.ErrCorrupt
	}
	return QualityRequest{r.ID, r.Profile.Policy, runner, spec, plan, c.Head, c.Diff, rec.Input, rec.Epoch, slices.Clone(criteria)}, nil
}
func stepQA(s *Step, runner string) (QualityRequest, error) {
	var expected, plan []phase.Criterion
	var candidate CandidateEvidence
	if s.Inputs["spec"].Decode("acceptance.json", &expected) != nil || s.Inputs["qa_plan"].Decode("qa_plan.json", &plan) != nil || !slices.Equal(expected, plan) || s.Inputs["implement"].Decode("candidate.json", &candidate) != nil || len(s.Inputs["implement"]["candidate.patch"]) == 0 || candidate.Diff != domain.Hash(s.Inputs["implement"]["candidate.patch"]) {
		return QualityRequest{}, domain.ErrCorrupt
	}
	return requestQA(s.Run, s.Run.Records["qa_execute"], s.Run.Records["qa_plan"].Output, candidate, expected, runner)
}

// A nonzero process exit cannot pass even if every case says "passed".
// Only an observed requirement failure authorizes bounded rework. A skipped
// requirement or an unexplained nonzero exit needs operator attention.
func (q QualityReport) assess(req QualityRequest, logs []byte) (string, error) {
	if q.Subject != domain.Key(req) || q.SHA != req.Head || !domain.Digest(q.CommandHash) || len(logs) == 0 || len(logs) > 1<<20 || domain.Hash(logs) != q.LogDigest || !utf8.Valid(logs) || domain.Sensitive(logs) || q.DurationMS < 0 || q.DurationMS > 180000 || q.Exit < 0 || q.Exit > 255 || len(q.Cases) != len(req.Criteria) || q.CoverageBasisPoints != nil && (*q.CoverageBasisPoints < 0 || *q.CoverageBasisPoints > 10000) {
		return "", domain.ErrCorrupt
	}
	expected := map[string]string{}
	for _, c := range req.Criteria {
		if !domain.ID(c.ID) || !domain.ID(c.Check) || expected[c.ID] != "" {
			return "", domain.ErrDenied
		}
		expected[c.ID] = c.Check
	}
	failed, skipped := false, false
	for _, v := range q.Cases {
		if check, ok := expected[v.Criterion]; !ok || check != v.Check {
			return "", domain.ErrCorrupt
		}
		delete(expected, v.Criterion)
		switch v.Status {
		case "passed":
			if v.Reason != "" {
				return "", domain.ErrCorrupt
			}
		case "failed":
			if !slices.Contains([]string{"assertion", "contract", "regression"}, v.Reason) {
				return "", domain.ErrCorrupt
			}
			failed = true
		case "skipped":
			if !slices.Contains([]string{"unavailable", "disabled", "precondition"}, v.Reason) {
				return "", domain.ErrCorrupt
			}
			skipped = true
		default:
			return "", domain.ErrCorrupt
		}
	}
	if skipped {
		return "blocked", nil
	}
	if failed {
		return "rework", nil
	}
	if q.Exit != 0 {
		return "blocked", nil
	}
	return "ok", nil
}

func (q Quality) Execute(ctx context.Context, s *Step) error {
	if s.Node.ID != "qa_execute" {
		if q.Next == nil {
			return domain.ErrDenied
		}
		return q.Next.Execute(ctx, s)
	}
	if q.Run == nil || s.Node.Kind != "check" || s.Run.Workflow.Mode != "preview" && s.Run.Workflow.Mode != "production" {
		return domain.ErrDenied
	}
	req, e := stepQA(s, q.RunnerDigest)
	if e != nil {
		return e
	}
	snapshot := domain.Key(req)
	result, log, e := q.Run(ctx, req)
	if e != nil {
		return e
	}
	if snapshot != domain.Key(req) {
		return domain.ErrCorrupt
	}
	outcome, e := result.assess(req, log)
	if e != nil {
		return e
	}
	s.Result.Action = outcome
	if outcome == "blocked" {
		s.Result.Reason = "incomplete_checks"
	}
	if outcome == "rework" {
		s.Result.Reason = "qa_failure"
	}
	s.Output["test.log"] = slices.Clone(log)
	return s.Output.JSON("qa_results.json", result)
}
func checkedQA(req QualityRequest, b artifacts.Bundle, expect string) (QualityReport, error) {
	var report QualityReport
	if b.Decode("qa_results.json", &report) != nil {
		return report, domain.ErrCorrupt
	}
	outcome, e := report.assess(req, b["test.log"])
	if e != nil || outcome != expect {
		return report, domain.ErrDenied
	}
	return report, nil
}
