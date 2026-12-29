package design

import (
	_ "embed"
	"fmt"
	"html"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/obahamondev/Minka/internal/domain"
)

// Only previously reviewed, embedded assets may be returned. A source is a
// provenance reference, never an instruction to fetch or execute content.
//
//go:embed icons/html5.svg
var badge []byte

type Mark struct {
	Technology string `json:"technology"`
	Source     string `json:"source"`
	License    string `json:"license"`
	Credit     string `json:"attribution"`
	Version    string `json:"version"`
	Digest     string `json:"digest"`
}

func approved(tech string) (Mark, bool) {
	if tech != "html5" {
		return Mark{}, false
	}
	m := Mark{"html5", "https://www.w3.org/html/logo/downloads/HTML5_Badge.svg", "CC BY 3.0", "W3C HTML5 Logo Badge · CC BY 3.0 · https://creativecommons.org/licenses/by/3.0/", "HTML5_Badge.svg LF", "sha256:6e3fc58300e722bcb19bd2909d84ab4166e0034e55c75034e6b72d58d62b752e"}
	return m, domain.Hash(badge) == m.Digest
}
func (m Model) marks() []Mark {
	var found []Mark
	for _, n := range m.Architecture.Nodes {
		if v, ok := approved(n.Tech); ok && !slices.Contains(found, v) {
			found = append(found, v)
		}
	}
	return found
}
func escape(s string) string { return html.EscapeString(s) }
func label(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max-1]) + "…"
}

type canvas struct{ strings.Builder }

func (c *canvas) put(format string, args ...any) { fmt.Fprintf(c, format, args...) }
func (c *canvas) text(x, y, size int, class, value string) {
	c.put(`<text x="%d" y="%d" font-size="%d" class="%s">%s</text>`, x, y, size, class, escape(value))
}
func (c *canvas) start(title, desc string, h int, scope Scope, source string) {
	c.put(`<svg xmlns="http://www.w3.org/2000/svg" role="img" aria-label="%s" viewBox="0 0 1160 %d" width="1160" height="%d"><title>%s</title><desc>%s</desc>`, escape(title), h, h, escape(title), escape(desc))
	c.WriteString(`<style>
 text{font-family:system-ui,sans-serif;fill:#192b40}.ink{font-weight:700}.muted{fill:#51617b}.mono,.small,.tag{font-family:monospace}.small{fill:#42536b}.tag{fill:#06685e;font-weight:bold;letter-spacing:1px}.paper{fill:#f6f9fc}.card{fill:white;stroke:#cedae8}.chip{fill:#dcf6f2}.rule{stroke:#dce4ee}.glyph{fill:none;stroke:#096e69;stroke-linecap:round;stroke-linejoin:round;stroke-width:1.8}
 @media(prefers-color-scheme:dark){text{fill:#edf6ff}.paper{fill:#101726}.card{fill:#182538;stroke:#344867}.muted,.small{fill:#b7c7de}.tag{fill:#56edce}.glyph{stroke:#60e5cc}.chip{fill:#153a3f}.rule{stroke:#41536d}}
 </style><rect class="paper" width="100%" height="100%" rx="20"/>`)
	c.text(40, 39, 13, "tag", "MINKA    /    SPEC     •     "+label(scope.Ticket, 30)+"    /    "+label(scope.Revision, 24))
	c.text(40, 83, 30, "ink", title)
	c.text(40, 112, 14, "muted", desc)
	c.text(40, h-25, 12, "small", source)
}
func (c *canvas) end() []byte { c.WriteString("</svg>"); return []byte(c.String()) }
func (c *canvas) icon(n Node, x, y int) {
	c.put(`<g transform="translate(%d %d)"><title>%s · %s</title><rect class="chip" width="48" height="48" rx="14"/>`, x, y, escape(n.Kind), escape(n.Tech))
	if _, ok := approved(n.Tech); ok {
		c.WriteString(strings.Replace(string(badge), "<svg ", `<svg x="10" y="8" width="28" height="32" `, 1))
	} else {
		shape := map[string]string{
			"client":   "M10 12H38V32H10Z M24 32V37M17 37H31M10 18H38",
			"database": "M12 15 C12 8 36 8 36 15 V33 C36 40 12 40 12 33Z M12 15 C12 22 36 22 36 15 M12 24 C12 31 36 31 36 24",
			"storage":  "M10 15L24 8L38 15V32L24 40L10 32Z M10 15L24 23L38 15 M24 23V40",
			"queue":    "M10 17H16V31H10Z M21 17H27V31H21Z M32 17H38V31H32Z M12 11H36 M30 7L36 11L30 15",
			"worker":   "M14 10H34V16H40V32H34V38H14V32H8V16H14Z M21 19L29 24L21 29Z",
			"identity": "M24 9L36 14V23Q36 33 24 39Q12 33 12 23V14Z M18 24L22 28L31 19",
			"function": "M12 34H17L24 14H32M16 22H28M29 28L37 36M29 36L37 28",
			"api":      "M17 14L7 24L17 34M31 14L41 24L31 34M27 12L21 36",
			"server":   "M11 11H37V21H11Z M11 27H37V37H11Z M16 16H19M16 32H19",
		}[n.Kind]
		if shape == "" {
			shape = "M8 16H20V28H8Z M28 21H40V33H28Z M20 22H24V27H28"
		}
		c.put(`<path class="glyph" d="%s"/>`, shape)
	}
	c.WriteString("</g>")
}
func color(kind string) string {
	switch kind {
	case "webhook", "callback":
		return "#b44d9d"
	case "enqueue", "consume", "event":
		return "#9462d5"
	case "read", "write":
		return "#158776"
	default:
		return "#3978c6"
	}
}
func tr(es bool, en, spanish string) string {
	if es {
		return spanish
	}
	return en
}
func edgeName(kind string, es bool) string {
	names := map[string][2]string{"api": {"API", "API"}, "webhook": {"WEBHOOK", "WEBHOOK"}, "enqueue": {"ENQUEUE", "ENCOLAR"}, "consume": {"CONSUME", "CONSUMIR"}, "read": {"READ", "LEER"}, "write": {"WRITE", "ESCRIBIR"}, "authenticate": {"AUTH", "ACCESO"}, "event": {"EVENT", "EVENTO"}, "callback": {"CALLBACK", "RETORNO"}, "integration": {"LINK", "ENLACE"}}
	v := names[kind]
	return tr(es, v[0], v[1])
}

// A shared node rail and a lane per directional edge keep cycles, fan-in
// and webhook callbacks visible. The keyed flow index carries full labels.
func (m Model) architecture(s Scope, source string, es bool) []byte {
	g := m.Architecture
	var c canvas
	nodes := slices.Clone(g.Nodes)
	slices.SortStableFunc(nodes, func(a, b Node) int { return strings.Compare(a.Boundary, b.Boundary) })
	byID := map[string]int{}
	pos := map[string]int{}
	boundary := ""
	y := 134
	for i, n := range nodes {
		if n.Boundary != boundary {
			y += 35
			boundary = n.Boundary
		}
		byID[n.ID] = i + 1
		pos[n.ID] = y
		y += 108
	}
	h := y + 125 + len(g.Edges)*112 + len(m.marks())*24
	c.start(tr(es, "System architecture", "Arquitectura del sistema"), tr(es, "Proposed design  /  No deployment evidence", "Diseño propuesto  /  Sin evidencia de despliegue"), h, s, source)
	boundary = ""
	for _, n := range nodes {
		y = pos[n.ID]
		if n.Boundary != boundary {
			c.text(40, y-12, 13, "tag", n.Boundary)
			boundary = n.Boundary
		}
		c.put(`<g><title>%s</title><rect x="38" y="%d" width="578" height="96" rx="14" class="card"/>`, escape(n.Purpose), y)
		c.icon(n, 55, y+22)
		c.text(120, y+25, 13, "tag", fmt.Sprintf("%02d    %s  ·  %s", byID[n.ID], strings.ToUpper(n.Kind), label(n.Tech, 31)))
		c.text(120, y+52, 18, "ink", label(n.Label, 39))
		c.text(120, y+76, 13, "muted", label(n.Purpose, 62))
		c.WriteString("</g>")
	}
	// Spread the ends on each card so several flows remain distinguishable.
	degrees := map[string]int{}
	used := map[string]int{}
	for _, e := range g.Edges {
		degrees[e.From]++
		degrees[e.To]++
	}
	port := func(id string) int { used[id]++; return pos[id] + 8 + 80*used[id]/(degrees[id]+1) }
	var notes []int
	for i, e := range g.Edges {
		x := 656 + i*12
		start, end := port(e.From), port(e.To)
		sign := 1
		if start > end {
			sign = -1
		}
		col := color(e.Kind)
		c.put(`<g><title>%s → %s · %s · %s</title><path fill="none" stroke="%s" stroke-width="2" d="M616 %d H%d q10 0 10 %d V%d q0 %d -10 %d H626"/><path fill="%s" d="M616 %d l11 -5 v10z"/><circle fill="%s" cx="616" cy="%d" r="3.5"/>`,
			escape(e.From), escape(e.To), escape(e.Kind), escape(e.Purpose), col, start, x-10, 10*sign, end-10*sign, 10*sign, 10*sign, col, end, col, start)
		c.put(`<circle cx="%d" cy="%d" r="11" class="card" />`, x, (start+end)/2)
		mid := (start + end) / 2
		c.text(x-7, mid+4, 11, "mono", fmt.Sprintf("%02d", i+1))
		if len(g.Edges) <= 8 && !slices.ContainsFunc(notes, func(v int) bool { return v > mid-83 && v < mid+83 }) {
			notes = append(notes, mid)
			c.text(794, mid-19, 13, "tag", fmt.Sprintf("%02d   %s · %s", i+1, edgeName(e.Kind, es), label(e.Protocol, 12)))
			what := e.Endpoint
			if what == "" {
				what = e.From + " → " + e.To
			}
			c.text(794, mid+5, 14, "mono", label(what, 37))
			c.text(794, mid+28, 13, "muted", label(strings.Join(e.Requirements, "   ·   "), 39))
		}
		c.WriteString("</g>")
	}
	y = pos[nodes[len(nodes)-1].ID] + 145
	c.text(40, y, 20, "ink", tr(es, "Directed flows", "Flujos dirigidos"))
	y += 19
	for i, e := range g.Edges {
		c.put(`<rect x="38" y="%d" width="1080" height="101" rx="12" class="card"/><rect x="54" y="%d" width="4" height="65" fill="%s" rx="2"/>`, y, y+17, color(e.Kind))
		c.text(74, y+26, 14, "tag", fmt.Sprintf("%02d   %s  ·  %s", i+1, edgeName(e.Kind, es), e.Protocol))
		c.text(74, y+53, 15, "ink", fmt.Sprintf("%02d   %s   →   %02d   %s", byID[e.From], e.From, byID[e.To], e.To))
		if e.Endpoint != "" {
			c.text(475, y+26, 13, "mono", label(e.Endpoint, 71))
		}
		c.text(74, y+78, 14, "muted", label(e.Purpose, 115))
		y += 112
	}
	for _, mark := range m.marks() {
		c.text(40, y+12, 12, "small", mark.Credit)
		y += 24
	}
	return c.end()
}

func (m Model) data(s Scope, source string, es bool) []byte {
	var c canvas
	h := 220
	if m.Stateless {
		h = 290
	}
	for _, st := range m.Stores {
		h += 50
		for _, e := range st.Entities {
			h += 134 + len(e.Fields)*34
		}
	}
	c.start(tr(es, "Data model", "Modelo de datos"), tr(es, "Proposed  /  Essential keys and relationships only", "Propuesto  /  Solo claves y relaciones esenciales"), h, s, source)
	y := 155
	if m.Stateless {
		c.text(40, 184, 22, "ink", tr(es, "N/A · Stateless design", "N/A · Diseño sin estado persistente"))
		c.text(40, 218, 15, "muted", tr(es, "No persistent store is specified.", "La propuesta no requiere almacenamiento persistente."))
	}
	for _, st := range m.Stores {
		c.text(40, y+17, 16, "tag", st.Node+"  /  "+st.Tech)
		y += 50
		for _, e := range st.Entities {
			c.put(`<g><title>%s</title><rect x="38" y="%d" width="1080" height="%d" rx="16" class="card"/>`, escape(e.Purpose), y, 116+34*len(e.Fields))
			c.text(58, y+30, 19, "ink", e.Name+"  ·  "+e.ID)
			c.text(58, y+56, 14, "muted", label(e.Purpose, 115))
			y += 83
			c.text(58, y, 12, "tag", tr(es, "KEY    FIELD", "CLAVE  CAMPO"))
			c.text(405, y, 12, "tag", tr(es, "TYPE", "TIPO"))
			c.text(564, y, 12, "tag", tr(es, "CLASSIFICATION", "CLASIFICACIÓN"))
			c.text(775, y, 12, "tag", tr(es, "RELATIONSHIP", "RELACIÓN"))
			for _, f := range e.Fields {
				key := ""
				if f.Primary {
					key = "PK "
				} else if f.Unique {
					key = "UQ "
				}
				if f.References != "" {
					key += "FK"
				}
				y += 34
				c.put(`<path class="rule" d="M58 %d H1090"/>`, y-23)
				c.text(58, y, 13, "tag", key)
				c.text(121, y, 13, "mono", label(f.ID, 33))
				c.text(405, y, 13, "mono", label(f.Type, 17))
				c.text(564, y, 13, "small", f.Classification)
				if f.References != "" {
					c.text(775, y, 12, "mono", "→ "+label(f.References, 31)+"  "+f.Cardinality)
				}
			}
			y += 51
			c.WriteString("</g>")
		}
	}
	return c.end()
}
