package phase

import (
	"github.com/obahamondev/Minka/internal/design"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/workflow"
	"slices"
	"strings"
)

// Design is the reviewable, provider-neutral architecture contract for a
// hosted project. The local pilot has a deliberately narrower plan.
type Design struct {
	Review                                                                  design.Model `json:"review,omitzero"`
	Project, Revision, Base, Requirement, Outcome, Risk, Rollout, Rollback  string
	Runtime, Artifact, Build, Target, Staging, Production, Data             string
	Security, Availability, Decision, Migration, MigrationCheck, ForwardFix string
	Alternatives, NonGoals, Interfaces                                      []string
	Criteria                                                                []Criterion
	Tasks                                                                   []Task
	Budget                                                                  domain.Budget
	CostMicros                                                              *int64
	NewScope, NewRegion, ProductionChange, Destructive                      bool
}
type Criterion struct{ ID, Input, Expected, Environment, Check string }
type Task struct {
	ID                     string
	Needs, Files, Criteria []string
}
type Policy struct {
	Project, Base, Target       string
	AllowedChecks, AllowedFiles []string
	Budget                      domain.Budget
	LowRiskAuto                 bool
}
type Assessment struct {
	Digest string
	Review bool
}

func (d Design) Assess(p Policy) (Assessment, error) {
	for _, v := range []string{d.Requirement, d.Outcome, d.Rollout, d.Rollback, d.Security, d.Availability, d.Decision, d.Runtime, d.Build, d.Staging, d.Data, d.Migration} {
		if !cleanText(v) {
			return Assessment{}, domain.ErrInvalid
		}
	}
	if !domain.ID(d.Revision) || !domain.ID(d.Project) || !domain.SHA(d.Base) || d.Project != p.Project || d.Base != p.Base || !slices.Contains([]string{"low", "medium", "high"}, d.Risk) || len(d.Alternatives) == 0 || len(d.NonGoals) == 0 || len(d.Interfaces) == 0 || len(d.Criteria) == 0 || len(d.Criteria) > 100 {
		return Assessment{}, domain.ErrInvalid
	}
	for _, v := range [][]string{d.Alternatives, d.NonGoals, d.Interfaces} {
		if !distinct(v, cleanText) {
			return Assessment{}, domain.ErrInvalid
		}
	}
	if !distinct(p.AllowedChecks, domain.ID) || !distinct(p.AllowedFiles, SafePath) || !domain.ID(d.Runtime) || !domain.ID(d.Build) || !domain.ID(d.Staging) || d.Production != "" && !domain.ID(d.Production) || d.ProductionChange && d.Production == "" {
		return Assessment{}, domain.ErrInvalid
	}
	options := map[string][]string{"ecs-fargate": {"oci"}, "lambda": {"oci", "lambda_zip"}, "vercel": {"vercel_prebuilt"}, "local": {"binary"}}
	if len(options[p.Target]) == 0 || !slices.Contains(options[d.Target], d.Artifact) || d.Production != "" && d.Production == d.Staging {
		return Assessment{}, domain.ErrDenied
	}
	if d.Migration == "none" && (d.MigrationCheck != "" || d.ForwardFix != "") {
		return Assessment{}, domain.ErrInvalid
	}
	if d.Migration != "none" && (d.Data == "none" || !cleanText(d.MigrationCheck) || !cleanText(d.ForwardFix) || !slices.Contains([]string{"expand-contract", "manual"}, d.Migration)) {
		return Assessment{}, domain.ErrDenied
	}
	if !d.Budget.Valid() || !p.Budget.Valid() || d.Budget.Turns > p.Budget.Turns || d.Budget.Attempts > p.Budget.Attempts || d.Budget.Rework > p.Budget.Rework || d.Budget.Seconds > p.Budget.Seconds || d.Budget.Spend > p.Budget.Spend || p.Budget.Tokens != nil && (d.Budget.Tokens == nil || *d.Budget.Tokens > *p.Budget.Tokens) {
		return Assessment{}, domain.ErrBudget
	}
	if d.CostMicros != nil && (*d.CostMicros < 0 || *d.CostMicros > d.Budget.Spend*1_000_000) {
		return Assessment{}, domain.ErrBudget
	}
	covered := map[string]bool{}
	expected := map[[3]string]string{}
	for _, c := range d.Criteria {
		if _, dup := covered[c.ID]; dup || !domain.ID(c.ID) || !cleanText(c.Input) || !cleanText(c.Expected) || !slices.Contains(p.AllowedChecks, c.Check) || !slices.Contains([]string{"local", "ci", "staging"}, c.Environment) {
			return Assessment{}, domain.ErrInvalid
		}
		key := [3]string{strings.TrimSpace(c.Input), c.Environment, c.Check}
		if prev, ok := expected[key]; ok && prev != c.Expected {
			return Assessment{}, domain.ErrConflict
		}
		expected[key] = c.Expected
		covered[c.ID] = false
	}
	var nodes []workflow.Node
	for _, task := range d.Tasks {
		nodes = append(nodes, workflow.Node{ID: task.ID, Needs: task.Needs})
		if len(task.Criteria) == 0 || !distinct(task.Criteria, domain.ID) || !distinct(task.Files, SafePath) {
			return Assessment{}, domain.ErrInvalid
		}
		for _, name := range task.Files {
			if !SafePath(name) || !slices.Contains(p.AllowedFiles, name) {
				return Assessment{}, domain.ErrDenied
			}
		}
		for _, id := range task.Criteria {
			if _, ok := covered[id]; !ok {
				return Assessment{}, domain.ErrInvalid
			}
			covered[id] = true
		}
	}
	if _, e := workflow.Order(nodes); e != nil {
		return Assessment{}, e
	}
	for _, ok := range covered {
		if !ok {
			return Assessment{}, domain.ErrInvalid
		}
	}
	manual := d.Review.Schema != "" || !p.LowRiskAuto || d.Risk != "low" || p.Target != d.Target || d.Destructive || d.NewScope || d.NewRegion || d.ProductionChange || d.Migration != "none" || d.CostMicros == nil || *d.CostMicros > 0
	return Assessment{Digest: domain.Key(p, d), Review: manual}, nil
}

func (d Design) Markdown() string {
	var b strings.Builder
	b.WriteString("# " + d.Project + " / " + d.Revision + "\n\n" + d.Requirement + "\n\n## Outcome\n" + d.Outcome + "\n\n## Non-goals\n" + strings.Join(d.NonGoals, "\n") + "\n\n## Acceptance\n")
	for _, c := range d.Criteria {
		b.WriteString("- " + c.ID + " [" + c.Environment + "] " + c.Input + " → " + c.Expected + " (" + c.Check + ")\n")
	}
	b.WriteString("\n## Decision\n" + d.Decision + "\n\n## Alternatives\n" + strings.Join(d.Alternatives, "\n") + "\n\n## Interfaces\n" + strings.Join(d.Interfaces, "\n") + "\n\n## Risk\n" + d.Risk + "\n\n## Rollout\n" + d.Rollout + "\n\n## Rollback\n" + d.Rollback + "\n")
	return b.String()
}
