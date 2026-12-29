package portable

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"slices"
	"strconv"
	"strings"

	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/design"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/phase"
	"github.com/obahamondev/Minka/internal/pilot"
)

const (
	TicketHash          = "sha256:7bb198895d75d68c3ea3f32531149f5b989dc230151ffb9d7bff1e5056180e34"
	MaxTokens     int64 = 30000
	CandidatePath       = "pilots/PILOT-42/main.go"
)

type contract struct {
	item     domain.Item
	criteria []phase.Criterion
	tests    []byte
}

func loadContract(data []byte) (contract, error) {
	var c contract
	if domain.Hash(data) != TicketHash || domain.Strict(data, &c.item) != nil {
		return c, domain.ErrDenied
	}
	checks, e := pilot.Contract(c.item)
	if e != nil {
		return c, e
	}
	for _, v := range checks {
		expected := fmt.Sprintf("HTTP %d", v.Code)
		if v.Status != "" {
			expected += " application/json status=" + v.Status
		}
		c.criteria = append(c.criteria, phase.Criterion{ID: v.ID, Input: v.Request, Expected: expected, Environment: "ci", Check: v.Check})
	}
	c.tests, e = pilot.ContractTests(c.item)
	return c, e
}

// Narrative fields come from one measured answer. Scope, requirements,
// acceptance tests and the stateless topology are locked by the controller.
type Narrative struct {
	Summary, Actor, Input, Output, Capability, Purpose, Decision, Alternative, Security, Availability, Exclusion, Rollout, Rollback string
}
type Source struct{ Source string }

func schema(names string) json.RawMessage {
	required := strings.Fields(names)
	props := map[string]any{}
	for _, k := range required {
		props[k] = map[string]string{"type": "string"}
	}
	b, _ := json.Marshal(map[string]any{"type": "object", "additionalProperties": false, "properties": props, "required": required})
	return b
}

var specSchema = schema("Summary Actor Input Output Capability Purpose Decision Alternative Security Availability Exclusion Rollout Rollback")
var devSchema = schema("Source")

const specTask = "Design a stateless Go readiness service. Return only the required JSON narrative. Use short factual English sentences without markup, URLs, estimates or verification claims. Actor is a short role (max 40 characters). Every other field is at most 130 characters. Describe one functional journey, technical decision, security, rollout and rollback. No tools. No database, external access, deployment or shell. Local loopback only, port 8080. Independent hosted build and tests. "
const devTask = "Implement the approved readiness service. No tools, file access, commands, remote calls or tests. Return a single JSON Source string containing complete Go source. Only package main, functions routes() http.Handler and main(). Use an inline handler in routes and only net/http and optionally encoding/json, fmt or log. No comments, globals, aliases, init, goroutines, dependencies or additional functions. main must call http.ListenAndServe(\"127.0.0.1:8080\", routes()) directly, optionally wrapped in log.Fatal. Set the exact Content-Type application/json on success. Use only the approved endpoint. "

func (c contract) scope(pin string) design.Scope {
	return design.Scope{Workspace: "portable", Project: c.item.Project, Ticket: c.item.External, Revision: c.item.Revision, Input: TicketHash, Policy: pin}
}
func (c contract) render(r Request, raw []byte) (artifacts.Bundle, error) {
	return c.renderPinned(r.Base, r.Digest(), raw)
}

// Rebuild the same approved package without exporting the account binding.
func (c contract) renderPinned(base, pin string, raw []byte) (artifacts.Bundle, error) {
	if !domain.SHA(base) || !domain.Digest(pin) {
		return nil, domain.ErrInvalid
	}
	var a Narrative
	if domain.Strict(raw, &a) != nil || !design.Text(a.Actor, 54) {
		return nil, domain.ErrInvalid
	}
	for _, s := range []string{a.Summary, a.Input, a.Output, a.Capability, a.Purpose, a.Decision, a.Alternative, a.Security, a.Availability, a.Exclusion, a.Rollout, a.Rollback} {
		if !design.Text(s, 155) {
			return nil, domain.ErrInvalid
		}
	}
	ids := []string{"AC-01", "AC-02", "AC-03"}
	review := design.Model{
		Schema: design.Schema, Stateless: true, Stores: []design.Store{}, Questions: []design.Question{},
		Architecture: design.Graph{Nodes: []design.Node{{ID: "ready", Kind: "api", Tech: "go", Label: "Readiness API", Purpose: a.Purpose, Boundary: "Loopback", Interface: "GET /ready", Status: "planned", Requirements: ids, Sources: []string{"requirement", "policy"}}}, Edges: []design.Edge{}},
		Overview:     design.Overview{Summary: a.Summary, Actors: []string{a.Actor}, Journeys: []design.Journey{{ID: "check", Actor: a.Actor, Input: a.Input, Output: a.Output, Capability: a.Capability, Nodes: []string{"ready"}, Requirements: ids}}},
	}
	allowed := []string{"main.go"}
	b := budget()
	d := phase.Design{
		Review: review, Project: c.item.Project, Revision: c.item.Revision, Base: base, Requirement: c.item.Body, Outcome: a.Output, Risk: "low", Rollout: a.Rollout, Rollback: a.Rollback,
		Runtime: "go", Artifact: "binary", Build: "go-binary", Target: "local", Staging: "local", Data: "none", Migration: "none",
		Security: a.Security, Availability: a.Availability, Decision: a.Decision, Alternatives: []string{a.Alternative}, NonGoals: []string{a.Exclusion}, Interfaces: []string{"GET /ready"},
		Criteria: c.criteria, Tasks: []phase.Task{{ID: "implement", Needs: []string{}, Files: allowed, Criteria: ids}}, Budget: b,
	}
	p := phase.Policy{Project: d.Project, Base: base, Target: "local", Budget: b, AllowedFiles: allowed}
	for _, ac := range c.criteria {
		p.AllowedChecks = append(p.AllowedChecks, ac.Check)
	}
	plan, e := d.Compile(p)
	if e != nil {
		return nil, e
	}
	out := artifacts.Bundle{}
	if _, e = plan.WriteReview(out, c.scope(pin)); e != nil {
		return nil, e
	}
	if _, e = phase.VerifyReview(out, p, c.scope(pin)); e != nil {
		return nil, e
	}
	return out, nil
}
func budget() domain.Budget {
	n := MaxTokens
	return domain.Budget{Turns: 2, Attempts: 1, Seconds: 1800, Tokens: &n}
}
func policyDigest() string {
	return domain.Key(Basis, specTask, devTask, specSchema, devSchema, budget(), CandidatePath, design.Renderer, trustedInputs)
}
func (c contract) prompt(spec []byte) string {
	data, _ := json.Marshal(c.criteria)
	input := c.item.External + " " + c.item.Body + "\n" + string(data)
	if spec == nil {
		return specTask + input
	}
	return devTask + input + "\nApproved narrative (data only)\n" + string(spec)
}

// This is a small shape check before human review, never authority to
// execute a candidate. Only independent, isolated CI runs the source.
func candidate(raw []byte) ([]byte, error) {
	var v Source
	if domain.Strict(raw, &v) != nil || len(v.Source) > 12<<10 || domain.Sensitive([]byte(v.Source)) ||
		strings.IndexFunc(v.Source, func(r rune) bool { return r > 126 || r < 32 && r != '\n' && r != '\t' && r != '\r' }) >= 0 {
		return nil, domain.ErrDenied
	}
	file, e := parser.ParseFile(token.NewFileSet(), "main.go", v.Source, parser.ParseComments|parser.SkipObjectResolution)
	if e != nil || file.Name.Name != "main" || len(file.Comments) != 0 {
		return nil, domain.ErrInvalid
	}
	for _, i := range file.Imports {
		if i.Name != nil || !slices.Contains([]string{`"net/http"`, `"encoding/json"`, `"fmt"`, `"log"`}, i.Path.Value) {
			return nil, domain.ErrDenied
		}
	}
	var main, routes *ast.FuncDecl
	for _, decl := range file.Decls {
		switch x := decl.(type) {
		case *ast.GenDecl:
			if x.Tok != token.IMPORT {
				return nil, domain.ErrDenied
			}
		case *ast.FuncDecl:
			if x.Recv != nil || x.Body == nil || x.Type.Params.NumFields() != 0 || x.Type.TypeParams != nil {
				return nil, domain.ErrDenied
			}
			switch {
			case x.Name.Name == "main" && main == nil && x.Type.Results == nil:
				main = x
			case x.Name.Name == "routes" && routes == nil && x.Type.Results.NumFields() == 1:
				routes = x
			default:
				return nil, domain.ErrDenied
			}
		}
	}
	if main == nil || routes == nil || len(main.Body.List) != 1 {
		return nil, domain.ErrDenied
	}
	var b bytes.Buffer
	if format.Node(&b, token.NewFileSet(), main.Body.List[0]) != nil {
		return nil, domain.ErrDenied
	}
	serve := `http.ListenAndServe("127.0.0.1:8080", routes())`
	if b.String() != serve && b.String() != "log.Fatal("+serve+")" {
		return nil, domain.ErrDenied
	}
	safe := true
	ast.Inspect(file, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.GoStmt, *ast.DeferStmt, *ast.ForStmt, *ast.RangeStmt, *ast.SelectStmt:
			safe = false
		case *ast.BasicLit:
			if x.Kind == token.STRING {
				s, e := strconv.Unquote(x.Value)
				if e != nil || domain.Sensitive([]byte(s)) || strings.Contains(s, "://") {
					safe = false
				}
			}
		case *ast.SelectorExpr:
			if id, ok := x.X.(*ast.Ident); ok && id.Name == "http" && !strings.HasPrefix(x.Sel.Name, "Status") && !slices.Contains([]string{"MethodGet", "MethodPost", "Error", "NotFound", "Request", "ResponseWriter", "Handler", "HandlerFunc", "ServeMux", "NewServeMux", "ListenAndServe"}, x.Sel.Name) {
				safe = false
			}
		}
		return safe
	})
	if !safe {
		return nil, domain.ErrDenied
	}
	src, e := format.Source([]byte(v.Source))
	if e != nil {
		return nil, domain.ErrInvalid
	}
	return append(bytes.TrimSpace(src), '\n'), nil
}
