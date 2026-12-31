// Package workflow compiles trusted, versioned controller definitions.
package workflow

import (
	"bytes"
	"fmt"
	"github.com/obahamondev/Minka/internal/domain"
	"go.yaml.in/yaml/v3"
	"io"
	"slices"
)

type Node struct {
	ID          string `yaml:"id"`
	Kind        string
	Provider    string
	Context     string
	Needs       []string
	Emits       string
	Bind        string `yaml:"bind_to"`
	Environment string
	Enabled     *bool
}

func (n Node) Active() bool { return n.Enabled == nil || *n.Enabled }

type Workflow struct {
	Version  int
	ID       string `yaml:"id"`
	Mode     string
	Provider string
	Defaults struct {
		Production  struct{ Enabled bool }
		Concurrency struct {
			Tickets int
			Agents  int
			Writers int `yaml:"writers_per_checkout"`
		}
		Gates  struct{ Spec, Merge, Production string }
		Budget domain.Budget
	}
	Nodes []Node
}

func (w Workflow) Hash() string { return domain.Key(w) }

// Order is stable for nodes of equal rank. A graph with an unresolvable
// dependency never partially executes.
func Order(nodes []Node) ([]Node, error) {
	if len(nodes) == 0 || len(nodes) > 128 {
		return nil, domain.ErrInvalid
	}
	seen := map[string]bool{}
	for _, n := range nodes {
		if !domain.ID(n.ID) || seen[n.ID] {
			return nil, fmt.Errorf("duplicate or invalid node: %w", domain.ErrInvalid)
		}
		seen[n.ID] = true
		edges := map[string]bool{}
		for _, dep := range n.Needs {
			if !domain.ID(dep) || edges[dep] {
				return nil, domain.ErrInvalid
			}
			edges[dep] = true
		}
	}
	done := map[string]bool{}
	var sorted []Node
	for len(sorted) < len(nodes) {
		prev := len(sorted)
		for _, n := range nodes {
			if done[n.ID] {
				continue
			}
			ready := true
			for _, need := range n.Needs {
				if !done[need] {
					ready = false
					break
				}
			}
			if ready {
				done[n.ID] = true
				sorted = append(sorted, n)
			}
		}
		if len(sorted) == prev {
			return nil, fmt.Errorf("cyclic or missing dependency: %w", domain.ErrInvalid)
		}
	}
	return sorted, nil
}

// The short provider pilot stops at independent local checks. It cannot
// inherit a broker, CI, release or deployment node from the full workflow.
var pilotNodes = []struct{ id, kind string }{
	{"intake", "script"}, {"triage", "script"}, {"spec", "agent"}, {"spec_gate", "wait"},
	{"implement", "agent"}, {"local_build", "check"}, {"qa_plan", "script"}, {"qa_execute", "check"},
}

var deliveryNodes = []struct{ id, kind string }{
	{"intake", "script"}, {"triage", "agent"}, {"spec", "agent"}, {"spec_gate", "wait"}, {"implement", "agent"}, {"qa_plan", "agent"}, {"qa_execute", "check"}, {"review", "agent"}, {"ci", "check"}, {"ci_merge_gate", "wait"}, {"merge", "broker"}, {"post_merge_ci", "check"}, {"build", "release-build"}, {"staging", "deploy"}, {"verify_staging", "check"}, {"promotion_gate", "wait"}, {"production", "deploy"}, {"verify_production", "check"},
}

func Parse(data []byte) (Workflow, error) {
	var w Workflow
	if len(data) > 65536 {
		return w, domain.ErrInvalid
	}
	d := yaml.NewDecoder(bytes.NewReader(data))
	d.KnownFields(true)
	if e := d.Decode(&w); e != nil || d.Decode(new(any)) != io.EOF {
		return w, fmt.Errorf("invalid workflow YAML: %w", domain.ErrInvalid)
	}
	sorted, e := Order(w.Nodes)
	if e != nil {
		return w, e
	}
	w.Nodes = sorted
	return w, w.Validate()
}

// Version 1 uses a closed set of evidence types and gate subjects. Changing
// one of these contracts requires a new compiler version and an executor.
var schemas = map[string]string{
	"intake": "work-item.v1", "triage": "triage.v1", "spec": "spec-bundle.v1",
	"implement": "candidate.v1", "local_build": "local-build.v1",
	"qa_plan": "qa-plan.v1", "qa_execute": "qa-evidence.v1", "review": "review.v1",
	"ci": "checks.v1", "merge": "merge.v1", "post_merge_ci": "final-checks.v1",
	"build": "release-artifact.v1", "staging": "staging-deploy.v1", "verify_staging": "staging-evidence.v1",
}
var subjects = map[string]string{
	"spec_gate":      "spec-bundle.digest",
	"ci_merge_gate":  "candidate.sha+required_checks.digest",
	"promotion_gate": "release-artifact.digest+deployment-profile.digest+staging-evidence.digest",
}

// Validate additionally checks the non-bypassable feature workflow. Graph
// validity alone cannot prove a deployment follows a successful check.
func (w Workflow) Validate() error {
	d := w.Defaults
	required := deliveryNodes
	if w.Mode == "pilot" {
		required = pilotNodes
		if d.Budget.Turns != 2 || d.Budget.Attempts != 1 || d.Budget.Rework != 0 || d.Budget.Spend != 0 || d.Budget.Tokens == nil {
			return domain.ErrDenied
		}
	}
	if w.Version != 1 || !domain.ID(w.ID) || !domain.ID(w.Provider) || (w.Mode == "fixture" || w.Mode == "pilot") && w.Provider != "codex" || !slices.Contains([]string{"fixture", "preview", "production", "pilot"}, w.Mode) || !d.Budget.Valid() || len(w.Nodes) != len(required) {
		return domain.ErrInvalid
	}
	if d.Concurrency.Tickets != 1 || d.Concurrency.Agents != 1 || d.Concurrency.Writers != 1 || d.Gates.Spec != "manual" || d.Gates.Merge != "manual" || d.Gates.Production != "manual" || d.Production.Enabled != (w.Mode == "production") {
		return domain.ErrDenied
	}
	known := map[string]bool{}
	for i, n := range w.Nodes {
		inputs := map[string]bool{}
		for _, id := range n.Needs {
			if !known[id] || inputs[id] {
				return domain.ErrInvalid
			}
			inputs[id] = true
		}
		known[n.ID] = true
		if n.Emits != "" && !domain.ID(n.Emits) {
			return domain.ErrInvalid
		}
		if n.ID != required[i].id || n.Kind != required[i].kind || i > 0 && !slices.Contains(n.Needs, required[i-1].id) {
			return fmt.Errorf("unsafe workflow edge at %d: %w", i, domain.ErrInvalid)
		}
		if n.Emits != schemas[n.ID] || n.Bind != subjects[n.ID] {
			return fmt.Errorf("invalid evidence contract at %s: %w", n.ID, domain.ErrDenied)
		}
		if n.Kind != "agent" && (n.Provider != "" || n.Context != "") || n.Kind != "deploy" && n.Environment != "" {
			return domain.ErrDenied
		}
		production := n.ID == "production" || n.ID == "verify_production"
		if n.Active() != (!production || d.Production.Enabled) || n.Kind == "agent" && (n.Context != "fresh" || n.Provider != w.Provider) || n.Kind == "deploy" && n.Environment != n.ID {
			return domain.ErrDenied
		}
	}
	return nil
}
