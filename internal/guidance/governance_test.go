package guidance

import (
	"slices"
	"testing"

	"github.com/obahamondev/Minka"
	"github.com/obahamondev/Minka/internal/workflow"
)

func TestGovernanceProjection(t *testing.T) {
	w, e := workflow.Parse(minka.PreviewWorkflow())
	if e != nil {
		t.Fatal(e)
	}
	p, e := Plan(sample, Request{Message: "Reorder the checks", Justification: "Align with the design", Before: []string{"one", "two"}, After: []string{"two", "one"}, RestartNode: "build"}, w)
	if e != nil || p.RestartNode != "spec" || len(p.CriteriaDiff) != 2 || p.CriteriaDiff[1].ID != "AC-02" ||
		p.CriteriaDiff[1].Before != "two" || p.CriteriaDiff[1].After != "one" || !slices.Contains(p.Risks, "acceptance_reordered") ||
		p.IncrementalDebt != nil || len(p.Questions) != 1 || !p.RequiresApproval {
		t.Fatal("criterion identity or required review was lost", e)
	}
	summary, e := Summarize(sample, []Event{
		{Seq: 7, Kind: "review_requested", Phase: "spec", State: "pending"},
		{Seq: 16, Kind: "review_decided", Phase: "spec", State: "answered"},
	})
	if e != nil || summary.Latest.Next != "review_answer" || summary.Latest.Seq != 16 || summary.Usage != nil {
		t.Fatal("unobserved progression or charges", e)
	}
}
