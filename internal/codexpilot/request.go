//go:build linux

package codexpilot

import (
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/engine"
	"github.com/obahamondev/Minka/internal/phase"
	"github.com/obahamondev/Minka/internal/pilot"
	"github.com/obahamondev/Minka/internal/workflow"
	"strings"
)

// Request is an offline description of exactly one ticket. Its review
// digest is a pin for the operator, never permission to start a model.
type Request struct {
	Ticket, Workflow, Base, TestSource string
	Triage                             phase.Triage
	Criteria                           []pilot.Criterion
	Budget                             domain.Budget
}

func triage(item domain.Item, input string) phase.Triage {
	t := phase.Triage{Route: "implement", Type: "feature", Priority: "P2", Risk: "low", Estimate: "small", Scope: []string{"main.go"}, Excluded: []string{"remote delivery"}, Evidence: []string{input}}
	t.Priority = t.EffectivePriority(item)
	return t
}

func Prepare(item domain.Item, w workflow.Workflow) (Request, error) {
	var empty Request
	b := w.Defaults.Budget
	if !strings.HasPrefix(item.Binding, "local:") || w.Mode != "pilot" || w.Validate() != nil || b.Seconds > 1800 || *b.Tokens > 30000 {
		return empty, domain.ErrDenied
	}
	checks, e := pilot.Contract(item)
	if e != nil {
		return empty, e
	}
	source, e := pilot.ContractTests(item)
	if e != nil {
		return empty, e
	}
	ticket := domain.Key(item)
	route := triage(item, ticket)
	if result, e := route.RouteFor(item); e != nil || result != "implement" {
		return empty, domain.ErrDenied
	}
	return Request{Ticket: ticket, Workflow: w.Hash(), Base: engine.Base, TestSource: domain.Hash(source), Triage: route, Criteria: checks, Budget: b}, nil
}
func (r Request) Digest() string { return domain.Key("minka.pilot.request.v1", r) }
