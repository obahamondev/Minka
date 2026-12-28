// Package phase validates decisions at the boundary between agents and the controller.
package phase

import (
	"fmt"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/workflow"
	"path"
	"slices"
	"strings"
)

type Child struct {
	ID, Summary string
	Needs       []string
}
type Triage struct {
	Route        string   `json:"route"`
	Type         string   `json:"type"`
	Priority     string   `json:"priority"`
	Risk         string   `json:"risk"`
	Estimate     string   `json:"estimated_work"`
	Scope        []string `json:"scope"`
	Excluded     []string `json:"out_of_scope"`
	Dependencies []string `json:"dependency_ids"`
	Evidence     []string `json:"evidence"`
	Questions    []string `json:"questions"`
	Duplicate    string   `json:"duplicate_of"`
	Children     []Child  `json:"children,omitempty"`
}

func (t Triage) Validate() error {
	if !slices.Contains([]string{"implement", "investigate", "split", "needs_input", "duplicate", "reject"}, t.Route) || !slices.Contains([]string{"feature", "bug", "incident", "refactor", "maintenance"}, t.Type) || !slices.Contains([]string{"P0", "P1", "P2", "P3"}, t.Priority) || !slices.Contains([]string{"low", "medium", "high"}, t.Risk) || !slices.Contains([]string{"small", "medium", "large"}, t.Estimate) || len(t.Scope) == 0 || len(t.Evidence) == 0 {
		return domain.ErrInvalid
	}
	if t.Route == "duplicate" && !domain.ID(t.Duplicate) {
		return domain.ErrInvalid
	}
	if t.Route == "split" {
		if len(t.Children) < 2 || len(t.Children) > 10 {
			return domain.ErrInvalid
		}
		var nodes []workflow.Node
		for _, child := range t.Children {
			if child.Summary == "" {
				return domain.ErrInvalid
			}
			nodes = append(nodes, workflow.Node{ID: child.ID, Needs: child.Needs})
		}
		_, e := workflow.Order(nodes)
		return e
	}
	if len(t.Children) > 0 {
		return domain.ErrInvalid
	}
	return nil
}
func (t Triage) RouteFor(i domain.Item) (string, error) {
	if e := t.Validate(); e != nil {
		return "", e
	}
	if i.Disposition() != "ready" || t.Route == "implement" && (len(t.Questions) > 0 || len(t.Dependencies) > 0 || t.Risk == "high") {
		return "needs_input", nil
	}
	return t.Route, nil
}
func (t Triage) EffectivePriority(i domain.Item) string {
	if i.Priority != nil {
		return fmt.Sprintf("P%d", *i.Priority)
	}
	return t.Priority
}

type Finding struct {
	Severity, Path, Criterion, Detail string
	Line                              int
}
type Review struct {
	Verdict, SHA, Risk, Evidence string
	Findings                     []Finding
}

func (r Review) Validate(head, evidence string) error {
	if r.SHA != head || !domain.SHA(head) || r.Evidence != evidence || !domain.Digest(evidence) || !slices.Contains([]string{"pass", "changes_requested", "blocked"}, r.Verdict) || !slices.Contains([]string{"low", "medium", "high"}, r.Risk) {
		return domain.ErrInvalid
	}
	if r.Verdict == "changes_requested" && len(r.Findings) == 0 {
		return domain.ErrInvalid
	}
	for _, f := range r.Findings {
		if !slices.Contains([]string{"low", "medium", "high", "critical"}, f.Severity) || !SafePath(f.Path) || f.Criterion == "" || f.Detail == "" || f.Line < 1 {
			return domain.ErrInvalid
		}
		if r.Verdict == "pass" && (f.Severity == "high" || f.Severity == "critical") {
			return domain.ErrDenied
		}
	}
	return nil
}
func SafePath(name string) bool {
	if name == "" || name == "." || strings.ContainsAny(name, "\\:\x00\r\n") || name != path.Clean(name) || strings.HasPrefix(name, "/") {
		return false
	}
	for _, part := range strings.Split(strings.ToLower(name), "/") {
		if part == ".." || part == ".git" || part == ".github" || strings.HasPrefix(part, ".env") || part == ".gitmodules" || part == ".gitattributes" || part == ".minka" || strings.HasSuffix(part, ".pem") {
			return false
		}
	}
	return true
}
func ValidateDiff(files map[string][]byte, allowed []string) error {
	if len(files) == 0 || len(files) > 200 {
		return domain.ErrDenied
	}
	for file, data := range files {
		if !SafePath(file) || !slices.Contains(allowed, file) || len(data) > 1<<20 || strings.IndexByte(string(data), 0) >= 0 || domain.Sensitive(data) {
			return domain.ErrDenied
		}
	}
	return nil
}
