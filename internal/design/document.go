package design

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/domain"
)

type Entry struct {
	Media  string `json:"media_type"`
	Digest string `json:"sha256"`
	Size   int    `json:"bytes"`
}

type Manifest struct {
	Version  string           `json:"schema"`
	Renderer string           `json:"renderer"`
	Scope    Scope            `json:"scope"`
	Source   string           `json:"spec_digest"`
	Status   string           `json:"status"`
	Icons    []Mark           `json:"icons"`
	Files    map[string]Entry `json:"artifacts"`
}

const Index = "review-manifest.json"

func (m Manifest) Digest() string { b, _ := json.Marshal(m); return domain.Hash(b) }
func (m Manifest) Subject() string {
	return domain.Key("spec.review.v1", m.Scope, m.Source, m.Digest())
}

var required = map[string]string{
	"architecture.json": "application/json", "acceptance.json": "application/json", "delivery-plan.json": "application/json",
	"spec.md": "text/markdown", "functional.md": "text/markdown", "data-model.md": "text/markdown",
	"architecture.svg": "image/svg+xml", "data-model.svg": "image/svg+xml", "review.html": "text/html", "review.es.html": "text/html",
}

// Verify checks the immutable, already accepted digest. Recompile from the
// pinned policy before approving new content. Runtime metadata (turn proofs,
// etc.) belongs to the outer, separately content-addressed engine manifest.
func Verify(b artifacts.Bundle, s Scope, expected string) (Manifest, error) {
	var m Manifest
	if !s.Valid() || domain.Hash(b[Index]) != expected || b.Decode(Index, &m) != nil || m.Digest() != expected || m.Scope != s ||
		m.Version != Schema || m.Renderer != Renderer || m.Status != "planned" || m.Source != domain.Hash(b["architecture.json"]) || len(m.Files) != len(required) {
		return Manifest{}, domain.ErrCorrupt
	}
	for name, media := range required {
		f := m.Files[name]
		if f.Media != media || len(b[name]) != f.Size || f.Size == 0 || f.Digest != domain.Hash(b[name]) {
			return Manifest{}, domain.ErrCorrupt
		}
	}
	return m, nil
}

type Section struct {
	EN, ES string
	Rows   []string
}

func validSections(sec []Section) bool {
	if len(sec) == 0 || len(sec) > 40 {
		return false
	}
	for _, s := range sec {
		if !Text(s.EN, 80) || !Text(s.ES, 80) || len(s.Rows) == 0 || len(s.Rows) > 150 {
			return false
		}
		for _, v := range s.Rows {
			if !Text(v, 8192) {
				return false
			}
		}
	}
	return true
}
func (m Model) functional(exclusions []string) []Section {
	out := []Section{{"Summary", "Resumen", []string{m.Overview.Summary}}, {"Actors", "Actores", m.Overview.Actors}}
	for _, j := range m.Overview.Journeys {
		out = append(out, Section{j.ID + " · " + j.Actor, j.ID + " · " + j.Actor, []string{j.Capability, j.Input + " → " + j.Output, strings.Join(j.Requirements, ", ") + "  ·  " + strings.Join(j.Nodes, ", ")}})
	}
	out = append(out, Section{"Scope exclusions", "Fuera de alcance", exclusions})
	if len(m.Questions) > 0 {
		q := Section{EN: "Open questions", ES: "Preguntas abiertas"}
		for _, x := range m.Questions {
			q.Rows = append(q.Rows, x.ID+" · "+x.Prompt)
		}
		out = append(out, q)
	}
	return out
}
func (m Model) dataText() []Section {
	if m.Stateless {
		return []Section{{"N/A · Stateless", "N/A · Sin estado persistente", []string{"No persistent data store / Sin almacenamiento persistente"}}}
	}
	var out []Section
	for _, s := range m.Stores {
		for _, e := range s.Entities {
			x := Section{EN: e.Name + " · " + s.Tech, ES: e.Name + " · " + s.Tech, Rows: []string{e.Purpose, e.Retention, strings.Join(e.Requirements, ", ")}}
			for _, f := range e.Fields {
				row := f.ID + " · " + f.Type + " · " + f.Classification
				if f.Primary {
					row += " · PK"
				} else if f.Unique {
					row += " · UQ"
				}
				if f.References != "" {
					row += " · FK → " + f.References + " (" + f.Cardinality + ")"
				}
				if f.Constraint != "" {
					row += " · " + f.Constraint
				}
				x.Rows = append(x.Rows, row)
			}
			out = append(out, x)
		}
	}
	return out
}
func markdown(title string, s Scope, digest string, sec []Section) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n%s · %s · %s · %s  \nProposed design · %s\n", title, s.Workspace, s.Project, s.Ticket, s.Revision, digest)
	for _, v := range sec {
		fmt.Fprintf(&b, "\n## %s\n\n", v.EN)
		for _, row := range v.Rows {
			b.WriteString("- " + row + "\n")
		}
	}
	return []byte(b.String())
}

// Render consumes only compiler-provided values. It makes no provider call,
// reads no environment variables and does not derive identity from the answer.
func (m Model) Render(b artifacts.Bundle, s Scope, c Contract, technical []Section, exclusions []string) (Manifest, error) {
	if !s.Valid() || !validSections(technical) || !unique(exclusions, 32, func(v string) bool { return Text(v, 8192) }) {
		return Manifest{}, domain.ErrInvalid
	}
	if err := m.Validate(c); err != nil {
		return Manifest{}, err
	}
	source := domain.Hash(b["architecture.json"])
	functional := m.functional(exclusions)
	data := m.dataText()
	b["spec.md"] = markdown("Technical specification", s, source, technical)
	b["functional.md"] = markdown("Functional overview", s, source, functional)
	b["data-model.md"] = markdown("Data model", s, source, data)
	b["architecture.svg"] = m.architecture(s, source, false)
	b["data-model.svg"] = m.data(s, source, false)
	b["review.html"] = m.document(s, source, technical, functional, data, false)
	b["review.es.html"] = m.document(s, source, technical, functional, data, true)
	man := Manifest{Version: Schema, Renderer: Renderer, Scope: s, Source: source, Status: "planned", Icons: m.marks(), Files: map[string]Entry{}}
	for name, media := range required {
		raw := b[name]
		if len(raw) == 0 || len(raw) > 256<<10 || domain.Sensitive(raw) {
			return Manifest{}, domain.ErrDenied
		}
		man.Files[name] = Entry{media, domain.Hash(raw), len(raw)}
	}
	if err := b.JSON(Index, man); err != nil {
		return Manifest{}, err
	}
	return man, nil
}

// Match requires deterministic recompilation, including icon provenance.
func Match(expected, actual artifacts.Bundle, scope Scope) (Manifest, error) {
	man, err := Verify(actual, scope, domain.Hash(expected[Index]))
	if err != nil {
		return Manifest{}, err
	}
	for name := range required {
		if !bytes.Equal(expected[name], actual[name]) {
			return Manifest{}, domain.ErrCorrupt
		}
	}
	return man, nil
}

type Change struct {
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	Action string `json:"action"`
	Before any    `json:"before,omitempty"`
	After  any    `json:"after,omitempty"`
}
type Delta struct {
	Before  string   `json:"before"`
	After   string   `json:"after"`
	Changes []Change `json:"changes"`
}

func compare[T any](d *Delta, kind string, old, next []T, key func(T) string) {
	a, b := map[string]T{}, map[string]T{}
	var keys []string
	for _, v := range old {
		k := key(v)
		a[k] = v
		keys = append(keys, k)
	}
	for _, v := range next {
		k := key(v)
		b[k] = v
		if _, ok := a[k]; !ok {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	for _, k := range keys {
		x, was := a[k]
		y, is := b[k]
		switch {
		case !was:
			d.Changes = append(d.Changes, Change{kind, k, "added", nil, y})
		case !is:
			d.Changes = append(d.Changes, Change{kind, k, "removed", x, nil})
		case domain.Key(x) != domain.Key(y):
			d.Changes = append(d.Changes, Change{kind, k, "changed", x, y})
		}
	}
}

// Diff operates on validated canonical data, never on user-supplied SVG.
func Diff(a, b Manifest, x, y Model, old, next []Section) (Delta, error) {
	l, r := a.Scope, b.Scope
	if !l.Valid() || !r.Valid() || l.Workspace != r.Workspace || l.Project != r.Project || l.Ticket != r.Ticket || l.Revision == r.Revision {
		return Delta{}, domain.ErrDenied
	}
	d := Delta{Before: a.Digest(), After: b.Digest(), Changes: []Change{}}
	compare(&d, "technical", old, next, func(v Section) string { return v.EN })
	compare(&d, "node", x.Architecture.Nodes, y.Architecture.Nodes, func(n Node) string { return n.ID })
	compare(&d, "edge", x.Architecture.Edges, y.Architecture.Edges, func(e Edge) string { return e.ID })
	compare(&d, "data_store", x.Stores, y.Stores, func(s Store) string { return s.Node })
	compare(&d, "journey", x.Overview.Journeys, y.Overview.Journeys, func(j Journey) string { return j.ID })
	compare(&d, "question", x.Questions, y.Questions, func(q Question) string { return q.ID })
	if x.Overview.Summary != y.Overview.Summary || !slices.Equal(x.Overview.Actors, y.Overview.Actors) {
		d.Changes = append(d.Changes, Change{"functional", "overview", "changed", x.Overview, y.Overview})
	}
	return d, nil
}
