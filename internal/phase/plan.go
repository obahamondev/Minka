package phase

import (
	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/workflow"
)

// DeliveryPlan carries the checked policy and a reviewable order. No text in
// the architecture document is a command or an authorization.
type DeliveryPlan struct {
	Assessment                                       Assessment
	Project, Revision, Base, Build, Target, Artifact string
	Budget                                           domain.Budget
	OrderedTasks                                     []Task
	Checks                                           map[string]string
}
type Plan struct {
	Design   Design
	Delivery DeliveryPlan
}

func (d Design) Compile(p Policy) (Plan, error) {
	a, e := d.Assess(p)
	if e != nil {
		return Plan{}, e
	}
	nodes := make([]workflow.Node, 0, len(d.Tasks))
	lookup := map[string]Task{}
	for _, v := range d.Tasks {
		lookup[v.ID] = v
		nodes = append(nodes, workflow.Node{ID: v.ID, Needs: v.Needs})
	}
	ordered, e := workflow.Order(nodes)
	if e != nil {
		return Plan{}, e
	}
	out := DeliveryPlan{Assessment: a, Project: d.Project, Revision: d.Revision, Base: d.Base, Build: d.Build, Target: d.Target, Artifact: d.Artifact, Budget: d.Budget, Checks: map[string]string{}}
	for _, n := range ordered {
		out.OrderedTasks = append(out.OrderedTasks, lookup[n.ID])
	}
	for _, c := range d.Criteria {
		out.Checks[c.ID] = c.Check
	}
	return Plan{d, out}, nil
}
func (p Plan) Write(b artifacts.Bundle) error {
	b["spec.md"] = []byte(p.Design.Markdown())
	for name, v := range map[string]any{"architecture.json": p.Design, "acceptance.json": p.Design.Criteria, "delivery-plan.json": p.Delivery} {
		if e := b.JSON(name, v); e != nil {
			return e
		}
	}
	for _, data := range b {
		if domain.Sensitive(data) || len(data) > 256<<10 {
			return domain.ErrDenied
		}
	}
	return nil
}
