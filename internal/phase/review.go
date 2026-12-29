package phase

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/design"
	"github.com/obahamondev/Minka/internal/domain"
)

// This instruction is signed as part of each role. The answer contains no
// tenant selector, icon bytes, user credentials or self-issued approval.
const DesignInstruction = " In the same answer include review.schema design-review.v1. Use only selected technologies (lowercase IDs, unknown if absent). Link every journey, component and flow to Criteria IDs in requirements. Each node has a unique ID, kind client/api/server/service/function/worker/queue/broker/database/storage/identity/integration/gateway/scheduler, a boundary, a purpose, status planned (unknown for unknown tech), sources containing requirement, decision, policy, interface or a criterion ID. Include a node with technology equal to Runtime. Use unique IDs starting with letters and only letters, numbers, underscore or hyphen. Interface is empty or an exact Interfaces value. Use directed edges api/webhook/callback with METHOD /path from Interfaces or enqueue/consume/event/read/write/authenticate/integration with empty endpoint. Use empty strings for unused optional text and empty arrays for absent collections. If Data is none set stateless true and data_stores empty. Otherwise match the data technology and node, one PK per entity, FK references entity.field, cardinality N:1, N:0..1, 1:1 or 0..1:1, field classification public/internal/confidential/restricted. Explain user journeys and reference every criterion. Never include markup, addresses, example records, secrets, reasoning, estimates without evidence or deployment claims. "

func (d Design) contract() design.Contract {
	c := design.Contract{Runtime: d.Runtime, Data: d.Data, Interfaces: d.Interfaces}
	for _, v := range d.Criteria {
		c.Criteria = append(c.Criteria, v.ID)
	}
	return c
}
func (d Design) CheckReview() error {
	raw, err := json.Marshal(d)
	if err != nil || len(raw) > 112<<10 || domain.Sensitive(raw) {
		return domain.ErrDenied
	}
	return d.Review.Validate(d.contract())
}

// Technical sections are a projection of the existing contract. There is
// no second copy of the requirements or free-form Markdown in the input.
func (p Plan) Sections() []design.Section {
	d := p.Design
	var sections []design.Section
	add := func(en, es string, rows ...string) {
		sections = append(sections, design.Section{EN: en, ES: es, Rows: rows})
	}
	add("Requirement", "Requisito", d.Requirement)
	add("Outcome", "Resultado", d.Outcome)
	add("Constraints", "Restricciones", d.Security, d.Availability)
	add("Decision", "Decisión", d.Decision, d.Runtime+" · "+d.Build+" · "+d.Artifact+" · "+d.Target+" · "+d.Data, d.Base)
	add("Environments", "Entornos", strings.TrimSpace(d.Staging+" "+d.Production))
	add("Alternatives", "Alternativas", d.Alternatives...)
	add("Interfaces", "Interfaces", d.Interfaces...)
	add("Non-goals", "Fuera de alcance", d.NonGoals...)
	checks := []string{}
	for _, c := range d.Criteria {
		checks = append(checks, c.ID+" · "+c.Input+" → "+c.Expected+" · "+c.Environment+" / "+c.Check)
	}
	add("Acceptance criteria", "Criterios de aceptación", checks...)
	tasks := []string{}
	for _, t := range p.Delivery.OrderedTasks {
		row := t.ID + " · " + strings.Join(t.Files, ", ") + " · " + strings.Join(t.Criteria, ", ")
		if len(t.Needs) > 0 {
			row += " · ← " + strings.Join(t.Needs, ", ")
		}
		tasks = append(tasks, row)
	}
	add("Tasks and dependencies", "Tareas y dependencias", tasks...)
	add("Data migration", "Migración de datos", strings.TrimSpace(d.Migration+" "+d.MigrationCheck+" "+d.ForwardFix))
	add("Risk", "Riesgo", d.Risk, fmt.Sprintf("NewScope=%t · NewRegion=%t · ProductionChange=%t · Destructive=%t", d.NewScope, d.NewRegion, d.ProductionChange, d.Destructive))
	add("Rollout", "Entrega", d.Rollout)
	add("Rollback", "Reversión", d.Rollback)
	tokens, estimate := "unknown", "unknown"
	if d.Budget.Tokens != nil {
		tokens = fmt.Sprint(*d.Budget.Tokens)
	}
	if d.CostMicros != nil {
		estimate = fmt.Sprintf("%d µUSD", *d.CostMicros)
	}
	add("Limits and estimate", "Límites y estimación", fmt.Sprintf("%d turns · %d attempts · %d rework · %d s · %s tokens · %d USD cap", d.Budget.Turns, d.Budget.Attempts, d.Budget.Rework, d.Budget.Seconds, tokens, d.Budget.Spend), "Estimate / Estimación · "+estimate)
	questions := []string{"—"}
	if len(d.Review.Questions) > 0 {
		questions = nil
		for _, q := range d.Review.Questions {
			questions = append(questions, q.ID+" · "+q.Prompt)
		}
	}
	add("Open questions", "Preguntas abiertas", questions...)
	return sections
}

// WriteReview is mandatory at the live SPEC boundary. Write is retained for
// reading older four-file plans, which cannot grant a new implementation.
func (p Plan) WriteReview(b artifacts.Bundle, s design.Scope) (design.Manifest, error) {
	if s.Project != p.Design.Project || s.Revision != p.Design.Revision || !s.Valid() || b == nil {
		return design.Manifest{}, domain.ErrStale
	}
	if err := p.Design.CheckReview(); err != nil {
		return design.Manifest{}, err
	}
	out := artifacts.Bundle{}
	if err := p.Write(out); err != nil {
		return design.Manifest{}, err
	}
	man, e := p.Design.Review.Render(out, s, p.Design.contract(), p.Sections(), p.Design.NonGoals)
	if e != nil {
		return design.Manifest{}, e
	}
	for name := range out {
		if _, exists := b[name]; exists {
			return design.Manifest{}, domain.ErrConflict
		}
	}
	for name, data := range out {
		b[name] = data
	}
	return man, nil
}

func VerifyReview(b artifacts.Bundle, policy Policy, scope design.Scope) (design.Manifest, error) {
	var d Design
	if b.Decode("architecture.json", &d) != nil {
		return design.Manifest{}, domain.ErrCorrupt
	}
	plan, err := d.Compile(policy)
	if err != nil {
		return design.Manifest{}, err
	}
	expected := artifacts.Bundle{}
	if _, err = plan.WriteReview(expected, scope); err != nil {
		return design.Manifest{}, err
	}
	return design.Match(expected, b, scope)
}
