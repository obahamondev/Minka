package design

import (
	"fmt"
	"strings"
)

// A portable, self-contained review document. All user text is escaped,
// styles and controls are fixed, links are local anchors or owned siblings.
// Keyboard zoom works through a native checkbox, panning through the focusable
// viewport. Expanded text alternatives remain available on low-power devices.
const head = `<!doctype html><html lang="%s"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta http-equiv="Content-Security-Policy" content="default-src 'none';style-src 'unsafe-inline';base-uri 'none';form-action 'none'">
<title>%s · Minka</title><style>
:root{color-scheme:light dark;--ink:#16283f;--muted:#4e6077;--brand:#07685d;--rule:#dbe2ed;--foot:#ecf7f6;--bg:#f4f7fb;--sheet:white;--nav:#20335b}
@media(prefers-color-scheme:dark){:root{--ink:#edf3ff;--muted:#bbcae1;--brand:#5fe6ce;--rule:#344867;--foot:#18373b;--bg:#0f1724;--sheet:#162234;--nav:#c3c8ff}}
*{box-sizing:border-box}body{margin:0;background:var(--bg);color:var(--ink);font:16px/1.58 system-ui,sans-serif;overflow-wrap:anywhere}
main{max-width:1160px;margin:auto;padding:2.2rem clamp(.8rem,4vw,3rem) 6rem}
header{padding:0 0 1.45rem}header div{display:flex;align-items:center;justify-content:space-between;gap:.65rem;flex-wrap:wrap}
header strong,small{color:var(--brand);font-size:.8rem;letter-spacing:.12em;font-weight:750}header span,code{font:13px/1.65 ui-monospace,monospace;color:var(--muted)}
h1{font-size:clamp(1.7rem,4vw,2.8rem);letter-spacing:-.045em;line-height:1.22;margin:1.2rem 0 .7rem}
h2{font-size:1.65rem;letter-spacing:-.025em;margin:.25rem 0 1rem}h3{font-size:1.05rem;margin:1.45rem 0 .5rem;color:var(--nav)}
nav{display:flex;gap:.2rem;background:var(--sheet);border:1px solid var(--rule);padding:.3rem;border-radius:14px;flex-wrap:wrap}
a{color:var(--brand);text-underline-offset:.22em}nav a{padding:.7rem .75rem;text-decoration:none;border-radius:9px;flex:auto;text-align:center;color:var(--nav);font-size:.92rem;font-weight:600}
nav a:hover,nav a:focus-visible,body:has(#functional:target) .v1,body:has(#architecture:target) .v2,body:has(#data-model:target) .v3,body:has(#technical:target) .v4{background:var(--foot);color:var(--brand)}
article{background:var(--sheet);padding:clamp(1rem,4.5vw,3.2rem);border:1px solid var(--rule);border-radius:18px;margin-top:1rem;scroll-margin:1rem}
article:target{border-color:var(--brand)}article>p,li{max-width:78ch}p{margin:.25rem 0 .7rem}li{padding:.3rem .2rem}ul{padding-left:1.3rem;margin:.3rem 0}
aside{padding:.8rem 1.15rem;background:var(--foot);border-left:4px solid var(--brand);margin:1.1rem 0}
summary,label{cursor:pointer;padding:.75rem 0;font-weight:600}details{border-bottom:1px solid var(--rule);padding:.35rem}
label{display:inline-block;margin-left:.4rem;color:var(--brand)}input{accent-color:var(--brand)}
figure{margin:0 0 1rem;overflow:auto;max-height:78vh;border:1px solid var(--rule);border-radius:14px;touch-action:pan-x pan-y pinch-zoom}
svg{display:block}figure>svg{width:100%%;height:auto}input:checked+label+figure>svg{width:150%%;min-width:1160px}
:focus-visible{outline:3px solid var(--brand);outline-offset:3px}footer{margin-top:2rem;font-size:.86rem}footer a{margin-right:1rem}
@media print{body{background:white;color:black;font-size:11pt}main{max-width:none;padding:0}nav,input,label,footer{display:none}article{break-before:page;padding:0;border:0}article:first-of-type{break-before:avoid}h2,h3{break-after:avoid}figure{max-height:none;overflow:visible}figure>svg{width:100%% !important;min-width:0!important;max-height:88vh}}
</style></head>`

func (m Model) document(s Scope, source string, technical, functional, data []Section, es bool) []byte {
	var b strings.Builder
	put := func(f string, a ...any) { fmt.Fprintf(&b, f, a...) }
	t := func(en, esText string) string { return tr(es, en, esText) }
	lang := t("en", "es")
	put(head, lang, escape(s.Ticket))
	put(`<body><main><header id="top"><div><strong>MINKA &nbsp; / &nbsp; %s</strong><a href="%s" hreflang="%s">%s</a></div>`,
		t("DESIGN REVIEW", "REVISIÓN DE DISEÑO"), t("review.es.html", "review.html"), t("es", "en"), t("Español", "English"))
	put(`<h1>%s &nbsp;·&nbsp; %s</h1><span>%s / %s</span><aside>%s</aside><code>%s</code></header><nav aria-label="%s">`,
		escape(s.Ticket), escape(s.Revision), escape(s.Workspace), escape(s.Project), t("Proposed design. Deployment and execution have not been verified.", "Diseño propuesto. La ejecución y el despliegue siguen sin verificar."), source, t("Sections", "Secciones"))
	titles := []string{t("Functional overview", "Resumen funcional"), t("Architecture", "Arquitectura"), t("Data model", "Modelo de datos"), t("Technical spec", "Spec técnico")}
	anchors := []string{"functional", "architecture", "data-model", "technical"}
	for i, v := range titles {
		put(`<a class="v%d" href="#%s">%s</a>`, i+1, anchors[i], v)
	}
	b.WriteString("</nav>")
	section := func(rows []Section) {
		for _, sec := range rows {
			put("<h3>%s</h3>", escape(t(sec.EN, sec.ES)))
			if len(sec.Rows) == 1 {
				put("<p>%s</p>", escape(sec.Rows[0]))
				continue
			}
			b.WriteString("<ul>")
			for _, r := range sec.Rows {
				put("<li>%s</li>", escape(r))
			}
			b.WriteString("</ul>")
		}
	}
	for i, v := range titles {
		put(`<article id="%s" tabindex="-1"><small>0%d &nbsp; / &nbsp; 04</small><h2>%s</h2>`, anchors[i], i+1, v)
		if i == 1 || i == 2 {
			put(`<input type="checkbox" id="zoom%d"><label for="zoom%d">%s</label><figure tabindex="0" aria-label="%s">`, i, i, t("Enlarge diagram", "Ampliar diagrama"), v)
			if i == 1 {
				b.Write(m.architecture(s, source, es))
			} else {
				b.Write(m.data(s, source, es))
			}
			b.WriteString("</figure>")
		}
		switch i {
		case 0:
			section(functional)
		case 1:
			put("<h3>%s</h3>", t("Components and boundaries", "Componentes y límites"))
			for _, n := range m.Architecture.Nodes {
				put(`<details id="node-%s"><summary>%s · %s</summary><p>%s</p><p>%s · %s · %s</p><code>%s %s</code><p>%s · %s</p></details>`,
					n.ID, escape(n.Label), escape(n.Tech), escape(n.Purpose), escape(n.Boundary), escape(n.Kind), escape(n.Status), n.ID, escape(n.Interface), escape(strings.Join(n.Requirements, ", ")), escape(strings.Join(n.Sources, ", ")))
			}
			put("<h3>%s</h3>", t("Directed flows", "Flujos dirigidos"))
			for _, e := range m.Architecture.Edges {
				put(`<details id="edge-%s"><summary>%s &nbsp; %s → %s · %s</summary><code>%s %s</code><p>%s</p><p>%s</p><p>%s</p><p>%s</p></details>`,
					e.ID, edgeName(e.Kind, es), e.From, e.To, escape(e.Protocol), e.ID, escape(e.Endpoint), escape(e.Purpose), escape(e.Security), escape(e.Retry), escape(strings.Join(e.Requirements, ", ")))
			}
			for _, v := range m.marks() {
				put("<p><code>%s · %s</code></p>", escape(v.Credit), escape(v.Source))
			}
		case 2:
			section(data)
		case 3:
			section(technical)
		}
		put(`<footer><a href="#top">%s</a><a href="%s" download>%s</a></footer></article>`, t("Back to top", "Volver arriba"), []string{"functional.md", "architecture.svg", "data-model.svg", "spec.md"}[i], t("Download", "Descargar"))
	}
	b.WriteString("</main></body></html>")
	return []byte(b.String())
}
