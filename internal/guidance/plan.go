// Package guidance projects recommendations and public progress from scoped
// records. There is no executor, grant, credential or workflow mutation here.
package guidance

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/workflow"
)

// Scope comes from an authorized, server-side ticket lookup.
type Scope struct {
	Workspace string `json:"workspace"`
	Project   string `json:"project"`
	Ticket    string `json:"ticket"`
	Revision  int64  `json:"revision"`
}

func (s Scope) valid() bool {
	return domain.ID(s.Workspace) && domain.ID(s.Project) && domain.ID(s.Ticket) &&
		s.Revision > 0 && !domain.Sensitive([]byte(strings.Join([]string{s.Workspace, s.Project, s.Ticket}, " ")))
}

// Before is the authoritative current list. Omit After to retain it.
type Request struct {
	Message       string   `json:"message"`
	Justification string   `json:"justification,omitempty"`
	RestartNode   string   `json:"restart_node,omitempty"`
	Before        []string `json:"before,omitempty"`
	After         []string `json:"after,omitempty"`
}

type Question struct {
	ID        string   `json:"id"`
	Prompt    string   `json:"prompt"`
	Options   []string `json:"options,omitempty"`
	AllowText bool     `json:"allow_text"`
}

const (
	Clarification = "clarification"
	NeedsInput    = "needs_input"
	Change        = "change"
)

// Acceptance IDs are positional in the design contract. Show a change in
// order even when the set of strings stayed the same.
type CriterionEdit struct {
	ID     string `json:"id"`
	Before string `json:"before,omitempty"`
	After  string `json:"after,omitempty"`
}

type Proposal struct {
	CriteriaDiff        []CriterionEdit `json:"criteria_diff,omitempty"`
	IncrementalDebt     *string         `json:"incremental_debt"`
	Scope               Scope           `json:"scope"`
	Kind                string          `json:"kind"`
	WorkflowDigest      string          `json:"workflow_digest"`
	Digest              string          `json:"digest"`
	RequiresApproval    bool            `json:"requires_approval"`
	RestartNode         string          `json:"restart_node,omitempty"`
	Affected            []string        `json:"affected,omitempty"`
	Gates               []string        `json:"gates,omitempty"`
	Added               []string        `json:"added,omitempty"`
	Removed             []string        `json:"removed,omitempty"`
	Questions           []Question      `json:"questions,omitempty"`
	Alternatives        []string        `json:"alternatives"`
	Risks               []string        `json:"risks,omitempty"`
	AdditionalTokens    *int64          `json:"additional_tokens"`
	AdditionalUSDMicros *int64          `json:"additional_usd_micros"`
	LostSeconds         *int64          `json:"lost_seconds"`
	ETA                 *Range          `json:"eta"`
}

func clean(v string, limit int) bool {
	return len(v) <= limit && utf8.ValidString(v) && !domain.Sensitive([]byte(v)) &&
		strings.IndexFunc(v, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' && r != '\r' }) < 0
}

func criteria(v []string) bool {
	if len(v) > 32 {
		return false
	}
	for i, s := range v {
		if !clean(s, 512) || s == "" || strings.TrimSpace(s) != s || slices.Contains(v[:i], s) {
			return false
		}
	}
	return true
}

// impact walks forward over the validated DAG. A gate is evidence that must
// be reviewed again, never an instruction to skip or grant it.
func impact(nodes []workflow.Node, start string) (affected, gates []string) {
	dirty := map[string]bool{start: true}
	for _, n := range nodes {
		if !n.Active() {
			continue
		}
		if !dirty[n.ID] && !slices.ContainsFunc(n.Needs, func(id string) bool { return dirty[id] }) {
			continue
		}
		dirty[n.ID] = true
		affected = append(affected, n.ID)
		if n.Kind == "wait" {
			gates = append(gates, n.ID)
		}
	}
	return
}

// Plan accepts the workflow pinned to this revision. A question may yield
// advice only. Free text never changes scope or authorizes a transition.
func Plan(scope Scope, r Request, w workflow.Workflow) (Proposal, error) {
	if !scope.valid() || !clean(r.Message, 2048) || strings.TrimSpace(r.Message) == "" ||
		!clean(r.Justification, 2048) || !criteria(r.Before) || !criteria(r.After) ||
		r.After != nil && len(r.After) == 0 || len(r.RestartNode) > 200 {
		return Proposal{}, domain.ErrInvalid
	}
	if err := w.Validate(); err != nil {
		return Proposal{}, err
	}
	p := Proposal{Scope: scope, WorkflowDigest: w.Hash(), Alternatives: []string{"keep_current_revision", "propose_new_revision"}}
	if r.After != nil {
		for i := 0; i < max(len(r.Before), len(r.After)); i++ {
			edit := CriterionEdit{ID: fmt.Sprintf("AC-%02d", i+1)}
			if i < len(r.Before) {
				edit.Before = r.Before[i]
			}
			if i < len(r.After) {
				edit.After = r.After[i]
			}
			if edit.Before != edit.After {
				p.CriteriaDiff = append(p.CriteriaDiff, edit)
			}
		}
		for _, s := range r.Before {
			if !slices.Contains(r.After, s) {
				p.Removed = append(p.Removed, s)
			}
		}
		for _, s := range r.After {
			if !slices.Contains(r.Before, s) {
				p.Added = append(p.Added, s)
			}
		}
	}
	// Criterion positions define AC identifiers. A reorder also changes the contract.
	changed := r.After != nil && !slices.Equal(r.Before, r.After)
	root := r.RestartNode
	if root != "" {
		idx := slices.IndexFunc(w.Nodes, func(n workflow.Node) bool { return n.ID == root })
		if idx < 0 || !w.Nodes[idx].Active() || w.Nodes[idx].Kind == "wait" {
			return Proposal{}, domain.ErrDenied
		}
	}
	// Rewriting the acceptance contract always invalidates the specification
	// and its approval, even if the caller requested a later restart.
	if changed && root != "intake" && root != "triage" {
		root = "spec"
	}
	reason := strings.TrimSpace(r.Justification)
	switch {
	case root == "" && reason == "" && strings.HasSuffix(strings.TrimSpace(r.Message), "?"):
		p.Kind = Clarification
		p.Alternatives = []string{"explain_current_criteria", "ask_for_examples"}
	case root == "":
		p.Kind = NeedsInput
		p.Questions = []Question{{ID: "intent", Prompt: "Which part of the current revision should we clarify or change?", Options: []string{"clarify", "change_criteria", "change_implementation"}, AllowText: true}}
	case reason == "":
		p.Kind = NeedsInput
		p.Questions = []Question{{ID: "justification", Prompt: "What outcome requires a new revision?", AllowText: true}}
	default:
		p.Kind = Change
		p.RequiresApproval = true
		p.Questions = []Question{{ID: "confirm_scope", Prompt: "Keep the current revision or request independent review of this change?", Options: slices.Clone(p.Alternatives)}}
		p.RestartNode = root
		p.Affected, p.Gates = impact(w.Nodes, root)
		p.Risks = []string{"prior_evidence_may_expire", "review_security_and_qa", "assess_debt_and_budget"}
		if len(p.Removed) > 0 {
			p.Risks = append(p.Risks, "acceptance_removed")
		} else if changed && len(p.Added) == 0 {
			p.Risks = append(p.Risks, "acceptance_reordered")
		}
	}
	p.Digest = domain.Key("guidance.proposal.v2", r, p)
	return p, nil
}
