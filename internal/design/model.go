// Package design validates the semantic portion of a single architect answer.
// The controller supplies the scope, policy and evidence. The model cannot
// choose a tenant, provide markup or attest a deployment.
package design

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/obahamondev/Minka/internal/domain"
)

const Schema = "design-review.v1"
const Renderer = "minka-design.v1"

type Scope struct {
	Workspace string `json:"workspace"`
	Project   string `json:"project"`
	Ticket    string `json:"ticket"`
	Revision  string `json:"revision"`
	Input     string `json:"input_digest"`
	Policy    string `json:"policy_digest"`
}

func (s Scope) Valid() bool {
	for _, v := range []string{s.Workspace, s.Project, s.Ticket, s.Revision} {
		if !domain.ID(v) || domain.Sensitive([]byte(v)) {
			return false
		}
	}
	return domain.Digest(s.Input) && domain.Digest(s.Policy)
}

type Model struct {
	Schema       string     `json:"schema"`
	Architecture Graph      `json:"architecture"`
	Stateless    bool       `json:"stateless"`
	Stores       []Store    `json:"data_stores"`
	Overview     Overview   `json:"functional_overview"`
	Questions    []Question `json:"questions"`
}

type Graph struct {
	Nodes []Node `json:"nodes"`
	Edges []Edge `json:"edges"`
}
type Node struct {
	ID           string   `json:"id"`
	Kind         string   `json:"kind"`
	Tech         string   `json:"technology"`
	Label        string   `json:"label"`
	Purpose      string   `json:"purpose"`
	Boundary     string   `json:"boundary"`
	Interface    string   `json:"interface"`
	Status       string   `json:"status"`
	Requirements []string `json:"requirements"`
	Sources      []string `json:"sources"`
}
type Edge struct {
	ID           string   `json:"id"`
	From         string   `json:"from"`
	To           string   `json:"to"`
	Kind         string   `json:"kind"`
	Protocol     string   `json:"protocol"`
	Endpoint     string   `json:"endpoint"`
	Purpose      string   `json:"purpose"`
	Security     string   `json:"security"`
	Retry        string   `json:"retry"`
	Requirements []string `json:"requirements"`
}
type Store struct {
	Node     string   `json:"node"`
	Tech     string   `json:"technology"`
	Entities []Entity `json:"entities"`
}
type Entity struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Purpose      string   `json:"purpose"`
	Retention    string   `json:"retention"`
	Requirements []string `json:"requirements"`
	Fields       []Field  `json:"fields"`
}
type Field struct {
	ID             string `json:"id"`
	Type           string `json:"type"`
	Primary        bool   `json:"primary"`
	Unique         bool   `json:"unique"`
	References     string `json:"references"`
	Cardinality    string `json:"cardinality"`
	Classification string `json:"classification"`
	Constraint     string `json:"constraint"`
}
type Overview struct {
	Summary  string    `json:"summary"`
	Actors   []string  `json:"actors"`
	Journeys []Journey `json:"journeys"`
}
type Journey struct {
	ID           string   `json:"id"`
	Actor        string   `json:"actor"`
	Capability   string   `json:"capability"`
	Input        string   `json:"input"`
	Output       string   `json:"output"`
	Requirements []string `json:"requirements"`
	Nodes        []string `json:"nodes"`
}
type Question struct {
	ID        string `json:"id"`
	Prompt    string `json:"prompt"`
	Mandatory bool   `json:"mandatory"`
}

// Values supplied independently by the technical compiler. Criterion IDs
// are the existing requirement links. The renderer never guesses a platform.
type Contract struct {
	Criteria      []string
	Runtime, Data string
	Interfaces    []string
}

var (
	symbol     = regexp.MustCompile("^[a-zA-Z][a-zA-Z0-9_-]{0,39}$")
	techID     = regexp.MustCompile("^[a-z][a-z0-9.+_-]{0,39}$")
	endpoint   = regexp.MustCompile("^(GET|HEAD|POST|PUT|PATCH|DELETE|OPTIONS) /[A-Za-z0-9/{}._-]*$")
	unsafeText = regexp.MustCompile("(?i)(<|>|://|www[.]|javascript:|data:|file:|[a-z0-9._%+-]+@[a-z0-9.-]+[.][a-z]{2,}|[?&](key|code|auth)=|!\\[|\\]\\(|\\]\\[|\\]\\s*:|-----BEGIN |(private reasoning|chain.of.thought)\\s*:)")
)

func Text(v string, limit int) bool {
	return utf8.ValidString(v) && strings.TrimSpace(v) != "" && utf8.RuneCountInString(v) <= limit && !domain.Sensitive([]byte(v)) && !unsafeText.MatchString(v) &&
		strings.IndexFunc(v, func(r rune) bool { return unicode.IsControl(r) || unicode.In(r, unicode.Cf) }) < 0
}
func optional(v string, limit int) bool { return v == "" || Text(v, limit) }
func one(v string, opts ...string) bool { return slices.Contains(opts, v) }
func unique(v []string, limit int, valid func(string) bool) bool {
	if len(v) == 0 || len(v) > limit {
		return false
	}
	for i, x := range v {
		if !valid(x) || slices.Contains(v[:i], x) {
			return false
		}
	}
	return true
}

func (m Model) Validate(c Contract) error {
	invalid := domain.ErrInvalid
	b, e := json.Marshal(m)
	if e != nil || len(b) > 64<<10 || domain.Sensitive(b) || m.Schema != Schema || !unique(c.Criteria, 100, symbol.MatchString) ||
		len(m.Architecture.Nodes) < 1 || len(m.Architecture.Nodes) > 24 || len(m.Architecture.Edges) > 36 || len(m.Questions) > 12 ||
		m.Questions == nil || m.Stores == nil || m.Architecture.Edges == nil {
		return invalid
	}
	ids := map[string]bool{}
	claim := func(id string) bool {
		key := strings.ToLower(id)
		if !symbol.MatchString(id) || ids[key] {
			return false
		}
		ids[key] = true
		return true
	}
	refs := func(list []string) bool {
		return unique(list, 100, func(r string) bool { return slices.Contains(c.Criteria, r) })
	}
	nodes := map[string]Node{}
	technologies := map[string]bool{}
	touched := map[string]bool{}
	provenance := func(s string) bool {
		return one(s, "requirement", "decision", "policy", "interface") || slices.Contains(c.Criteria, s)
	}
	runtime := false
	for _, n := range m.Architecture.Nodes {
		if !claim(n.ID) || !one(n.Kind, "client", "api", "server", "service", "function", "worker", "queue", "broker", "database", "storage", "identity", "integration", "gateway", "scheduler") ||
			!techID.MatchString(n.Tech) || !Text(n.Label, 48) || !Text(n.Purpose, 180) || !Text(n.Boundary, 40) || !optional(n.Interface, 96) ||
			!one(n.Status, "planned", "unknown") || (n.Tech == "unknown") != (n.Status == "unknown") || !refs(n.Requirements) || !unique(n.Sources, 12, provenance) {
			return invalid
		}
		if n.Interface != "" && !slices.Contains(c.Interfaces, n.Interface) {
			return domain.ErrConflict
		}
		if n.Tech == c.Runtime && one(n.Kind, "client", "api", "server", "service", "function", "worker") {
			runtime = true
		}
		nodes[n.ID] = n
		technologies[n.Tech] = true
	}
	if !runtime || c.Data != "none" && !technologies[c.Data] {
		return domain.ErrConflict
	}
	for _, a := range m.Architecture.Edges {
		f, t := nodes[a.From], nodes[a.To]
		if !claim(a.ID) || f.ID == "" || t.ID == "" || f.ID == t.ID || !Text(a.Protocol, 24) || !Text(a.Purpose, 135) || !refs(a.Requirements) ||
			!optional(a.Security, 96) || !optional(a.Retry, 96) || !optional(a.Endpoint, 96) {
			return invalid
		}
		switch a.Kind {
		case "api", "webhook", "callback":
			if !endpoint.MatchString(a.Endpoint) || strings.Contains(a.Endpoint, "..") || strings.Contains(a.Endpoint, "//") || !slices.Contains(c.Interfaces, a.Endpoint) ||
				(a.Kind == "webhook" && !strings.HasPrefix(a.Endpoint, "POST ")) || !one(t.Kind, "api", "server", "gateway", "service", "function", "worker", "integration") {
				return domain.ErrConflict
			}
		case "enqueue":
			if !one(t.Kind, "broker", "queue") || one(f.Kind, "broker", "queue") {
				return invalid
			}
		case "consume":
			if !one(f.Kind, "broker", "queue") || one(t.Kind, "broker", "queue") {
				return invalid
			}
		case "read", "write":
			if !one(t.Kind, "storage", "database") {
				return invalid
			}
		case "authenticate":
			if t.Kind != "identity" {
				return invalid
			}
		case "event", "integration":
		default:
			return invalid
		}
		if a.Endpoint != "" && !one(a.Kind, "api", "webhook", "callback") {
			return invalid
		}
		touched[f.ID] = true
		touched[t.ID] = true
	}
	for id := range nodes {
		if len(nodes) > 1 && !touched[id] {
			return invalid
		}
	}
	if err := m.validateData(c, nodes, claim, refs); err != nil {
		return err
	}
	o := m.Overview
	if !Text(o.Summary, 420) || !unique(o.Actors, 12, func(v string) bool { return Text(v, 54) }) || len(o.Journeys) < 1 || len(o.Journeys) > 24 {
		return invalid
	}
	covered := map[string]bool{}
	for _, j := range o.Journeys {
		if !claim(j.ID) || !slices.Contains(o.Actors, j.Actor) || !Text(j.Capability, 160) || !Text(j.Input, 160) || !Text(j.Output, 180) ||
			!refs(j.Requirements) || !unique(j.Nodes, 24, func(id string) bool { return nodes[id].ID != "" }) {
			return invalid
		}
		for _, id := range j.Requirements {
			if !slices.ContainsFunc(j.Nodes, func(n string) bool { return slices.Contains(nodes[n].Requirements, id) }) {
				return domain.ErrConflict
			}
			covered[id] = true
		}
	}
	for _, r := range c.Criteria {
		if !covered[r] {
			return domain.ErrConflict
		}
	}
	for _, q := range m.Questions {
		if !claim(q.ID) || !Text(q.Prompt, 300) {
			return invalid
		}
		if q.Mandatory {
			return domain.ErrWait
		}
	}
	return nil
}

func (m Model) validateData(c Contract, nodes map[string]Node, claim func(string) bool, refs func([]string) bool) error {
	if m.Stateless != (c.Data == "none") || m.Stateless != (len(m.Stores) == 0) || len(m.Stores) > 6 {
		return domain.ErrConflict
	}
	seen := map[string]bool{}
	keys := map[string]Field{}
	var foreign []Field
	for _, s := range m.Stores {
		n := nodes[s.Node]
		if seen[s.Node] || !one(n.Kind, "database", "storage") || s.Tech != n.Tech || len(s.Entities) == 0 || len(s.Entities) > 8 {
			return domain.ErrInvalid
		}
		seen[s.Node] = true
		for _, e := range s.Entities {
			if !claim(e.ID) || !Text(e.Name, 44) || !Text(e.Purpose, 150) || !Text(e.Retention, 120) || !refs(e.Requirements) || len(e.Fields) == 0 || len(e.Fields) > 10 {
				return domain.ErrInvalid
			}
			primary := 0
			names := map[string]bool{}
			for _, f := range e.Fields {
				field := strings.ToLower(f.ID)
				if !symbol.MatchString(f.ID) || names[field] || !symbol.MatchString(f.Type) || !one(f.Classification, "public", "internal", "confidential", "restricted") || !optional(f.Constraint, 100) {
					return domain.ErrInvalid
				}
				names[field] = true
				if f.Primary {
					primary++
				}
				if f.References != "" {
					if !one(f.Cardinality, "1:1", "0..1:1", "N:1", "N:0..1") || f.References == e.ID+"."+f.ID ||
						(f.Unique || f.Primary) != one(f.Cardinality, "1:1", "0..1:1") {
						return domain.ErrInvalid
					}
					foreign = append(foreign, f)
				} else if f.Cardinality != "" {
					return domain.ErrInvalid
				}
				keys[e.ID+"."+f.ID] = f
			}
			if primary != 1 {
				return domain.ErrInvalid
			}
		}
	}
	if len(keys) > 96 || len(foreign) > 32 {
		return domain.ErrBudget
	}
	for _, f := range foreign {
		target, ok := keys[f.References]
		if !ok || !target.Primary && !target.Unique || target.Type != f.Type {
			return domain.ErrConflict
		}
	}
	for id, n := range nodes {
		if one(n.Kind, "database", "storage") && !seen[id] {
			return domain.ErrConflict
		}
	}
	if !m.Stateless && !slices.ContainsFunc(m.Stores, func(s Store) bool { return s.Tech == c.Data }) {
		return domain.ErrConflict
	}
	return nil
}
