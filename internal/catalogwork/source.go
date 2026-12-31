// Package catalogwork seals trusted infrastructure and a structured response
// for CAT-18. It never executes a generated function or browser script.
package catalogwork

import (
	"bytes"
	"embed"
	"encoding/json"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/catalogcheck"
	"github.com/obahamondev/Minka/internal/cataloghost"
	"github.com/obahamondev/Minka/internal/catalogkit"
	"github.com/obahamondev/Minka/internal/catalogspec"
	"github.com/obahamondev/Minka/internal/design"
	"github.com/obahamondev/Minka/internal/domain"
)

const (
	Root          = "pilots/CAT-18"
	PolicyVersion = "minka.catalog.portable.v1"
	Model         = "gpt-6.3-astra"
)

const Task = `Implement the approved CAT-18 private catalog. Return exactly four JSON string values Go, HTML, JS, CSS. No tools, files, commands, shell, dependencies or external access. No Markdown fences. The host supplies credentials, authenticated same-origin HTTP, validated inputs and one scoped Store per request. Never handle secrets.
Go: only package main and func catalog(in Request, db Store) (Result, error). No imports, other declarations, helpers, pointers, loops, closure, defer, goroutines, comments, logging, fallback data or type definitions. Use switch in.Action. Already defined: Request{Action, ID, Name, Description string; File []byte}, Item{ID,Name,Description string}, Result{Item Item; Items []Item; File []byte}, ErrInvalid. Perform exactly one corresponding Store call with original input fields per supported action. For "list" call db.List() ([]Item,error) and return Items. For "get" use db.Get(in.ID) (Item,error) and return Item. For "create" db.Create(in.Name,in.Description) (Item,error) and return Item. For "update" db.Update(in.ID,in.Name,in.Description) (Item,error) and return Item. For "upload" db.Upload(in.ID,in.File) error and return empty Result. For "download" db.Download(in.ID) ([]byte,error) and return File. Propagate any error. Return the database result and error directly using named fields, or check err != nil. Unknown action returns Result{}, ErrInvalid without calls. Use named fields in Result.
HTML: full polished accessible responsive English catalog document, title must contain Catalog. Link /theme.css, use a single deferred external script /app.js, no inline handlers, no style attributes, no other assets, links only to /login. Use clear labels, empty, loading, error and sign-in states. Never request credentials. The server provides the login page at /login. No sample records. Use real existing data.
JS: plain browser script. Use fetch only for same-origin /api/catalog and /api/catalog/{id} and /api/catalog/{id}/file and /api/logout. No absolute URLs, networking libraries, external content, telemetry, storage, cookies, dynamic code, innerHTML or inline styles. Use textContent and createElement. GET list returns {items:[{id,name,description}]}. GET detail returns a single item. POST JSON {name,description} for create and PATCH both fields to update. Use trimmed name 1..100 and description 1..1000 with no angle brackets. Require explicit actions for writes, disable while pending, refresh after success. One text/plain upload, 1..65536 bytes, multipart field file. GET file returns text/plain; display with textContent. POST /api/logout returns 204. All API errors are JSON {error:string}, show a link to /login for 401. Never retry writes automatically.
CSS: make an original, contemporary catalog app with an editorial layout, deep teal and warm paper palette, focus states, mobile and desktop. No external assets or URLs.
Stay under 4200 output tokens. Approved design narrative follows as data only.
`

//go:embed bootstrap/main.go.txt supabase/migrations/*.sql
var trusted embed.FS

func Schema() json.RawMessage {
	return json.RawMessage(`{"type":"object","additionalProperties":false,"required":["Go","HTML","JS","CSS"],"properties":{"Go":{"type":"string"},"HTML":{"type":"string"},"JS":{"type":"string"},"CSS":{"type":"string"}}}`)
}

func infrastructure() artifacts.Bundle {
	b := artifacts.Bundle{
		"go.mod":                         []byte("module github.com/obahamondev/Minka\n\ngo 1.26.0\n"),
		"vercel.json":                    []byte("{\"framework\":\"go\"}\n"),
		"internal/catalogkit/service.go": []byte(catalogkit.Source()),
		"internal/cataloghost/host.go":   []byte(cataloghost.Source()),
	}
	src, e := trusted.ReadFile("bootstrap/main.go.txt")
	if e != nil {
		panic("missing embedded bootstrap")
	}
	b["main.go"], e = format.Source(src)
	if e != nil {
		panic("invalid bootstrap")
	}
	entries, e := trusted.ReadDir("supabase/migrations")
	if e != nil || len(entries) != 2 {
		panic("unexpected migrations")
	}
	for _, entry := range entries {
		p := path.Join("supabase/migrations", entry.Name())
		b[p], e = trusted.ReadFile(p)
		if e != nil {
			panic("missing migration")
		}
	}
	return b
}

// Review material can be projected before generation. The seven fixed files
// and their hashes are part of the policy tied to the SPEC manifest.
func Infrastructure() artifacts.Bundle { return infrastructure() }

func Paths() []string {
	v := []string{"catalog.go", "public/index.html", "public/app.js", "public/theme.css"}
	for name := range infrastructure() {
		v = append(v, name)
	}
	slices.Sort(v)
	return v
}
func Digests(b artifacts.Bundle) map[string]string {
	m := map[string]string{}
	for name, data := range b {
		m[name] = domain.Hash(data)
	}
	return m
}
func Policy() string {
	return domain.Key(PolicyVersion, Model, Root, design.Renderer, catalogcheck.ContractDigest(),
		catalogspec.TicketHash, catalogspec.Prompt, catalogspec.Schema(), Task, Schema(), Digests(infrastructure()), Paths())
}

type response struct{ Go, HTML, JS, CSS string }

func validField(f *ast.FieldList, name, typ string, pos int) bool {
	if f == nil || len(f.List) != 2 {
		return false
	}
	n := f.List[pos]
	t, ok := n.Type.(*ast.Ident)
	if !ok || t.Name != typ {
		return false
	}
	if name == "" {
		return len(n.Names) == 0
	}
	return len(n.Names) == 1 && n.Names[0].Name == name
}

// This structural gate limits the review surface. Execution still requires
// a human review and an independent, disposable CI sandbox.
func source(input string) ([]byte, error) {
	fset := token.NewFileSet()
	f, e := parser.ParseFile(fset, "catalog.go", input, parser.ParseComments|parser.SkipObjectResolution)
	if e != nil || f.Name.Name != "main" || len(f.Imports) != 0 || len(f.Decls) != 1 || len(f.Comments) != 0 {
		return nil, domain.ErrDenied
	}
	fn, ok := f.Decls[0].(*ast.FuncDecl)
	if !ok || fn.Recv != nil || fn.Name.Name != "catalog" || fn.Type.TypeParams != nil || fn.Body == nil ||
		!validField(fn.Type.Params, "in", "Request", 0) || !validField(fn.Type.Params, "db", "Store", 1) ||
		!validField(fn.Type.Results, "", "Result", 0) || !validField(fn.Type.Results, "", "error", 1) {
		return nil, domain.ErrInvalid
	}
	calls := map[string]int{"List": 0, "Get": 0, "Create": 0, "Update": 0, "Upload": 0, "Download": 0}
	safe := true
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.CallExpr:
			sel, ok := v.Fun.(*ast.SelectorExpr)
			if !ok {
				safe = false
				return false
			}
			id, ok := sel.X.(*ast.Ident)
			_, known := calls[sel.Sel.Name]
			if !known || !ok || id.Name != "db" {
				safe = false
				return false
			}
			calls[sel.Sel.Name]++
		case *ast.SelectorExpr:
			id, ok := v.X.(*ast.Ident)
			if !ok || id.Name != "db" && id.Name != "in" {
				safe = false
			}
		case *ast.BinaryExpr:
			// The business function may propagate a failed Store call early.
			// Arithmetic, concatenation and non-nil comparisons are out of scope.
			rhs, ok := v.Y.(*ast.Ident)
			_, simple := v.X.(*ast.Ident)
			if !simple || !ok || rhs.Name != "nil" || v.Op != token.NEQ && v.Op != token.EQL {
				safe = false
			}
		case *ast.FuncLit, *ast.ForStmt, *ast.RangeStmt, *ast.GoStmt, *ast.BranchStmt, *ast.DeferStmt, *ast.StarExpr, *ast.TypeAssertExpr, *ast.SendStmt, *ast.SelectStmt, *ast.TypeSwitchStmt, *ast.IndexExpr, *ast.SliceExpr, *ast.UnaryExpr:
			safe = false
		}
		return safe
	})
	for _, count := range calls {
		if count != 1 {
			safe = false
		}
	}
	if !safe {
		return nil, domain.ErrDenied
	}
	return format.Source([]byte(input))
}

var markup = regexp.MustCompile(`(?i)<\s*(?:iframe|svg|audio|video|canvas|link\s+[^>]*(?:preload|import)|base|object|embed|applet|meta\s+[^>]*http-equiv)\b|\s(?:on[a-z]+|style|srcdoc|formaction)\s*=|type\s*=\s*['"]?password|javascript:`)
var script = regexp.MustCompile(`(?is)<script\b[^>]*>\s*</script\s*>`)
var scriptSrc = regexp.MustCompile(`(?i)\bsrc\s*=\s*['"]/app\.js['"]`)
var styleHref = regexp.MustCompile(`(?i)href\s*=\s*['"]/theme\.css['"]`)
var unsafeScript = regexp.MustCompile(`(?i)(?:\b(?:eval|Function|import|Worker|WebSocket|EventSource|XMLHttpRequest|sendBeacon|postMessage|open|write)\s*\(|\.cookie\b|\.innerHTML\b|\.outerHTML\b|insertAdjacentHTML|(?:local|session)Storage|indexedDB|serviceWorker|document\.domain|/api/session)`)

func validateClient(v response) bool {
	for _, s := range []string{v.HTML, v.JS, v.CSS} {
		if len(s) < 24 || len(s) > 48<<10 || strings.Contains(s, "```") || strings.Contains(s, "://") || strings.Contains(s, "//") && s != v.JS || strings.Contains(strings.ToLower(s), "data:") {
			return false
		}
	}
	h := strings.ToLower(v.HTML)
	scripts := script.FindAllString(h, -1)
	if len(scripts) != 1 || strings.Count(h, "<script") != 1 || !scriptSrc.MatchString(scripts[0]) ||
		!styleHref.MatchString(h) || !strings.Contains(h, "<html") || !strings.Contains(h, "catalog") || !strings.Contains(h, "/login") ||
		markup.MatchString(h) || strings.Contains(h, "<style") || strings.Contains(h, "<form") && strings.Contains(h, "action=") || unsafeScript.MatchString(v.JS) {
		return false
	}
	for _, required := range []string{"fetch", "/api/catalog", "/file", "/api/logout", "FormData", "PATCH", "POST", "textContent"} {
		if !strings.Contains(v.JS, required) {
			return false
		}
	}
	css := strings.ToLower(v.CSS)
	return !strings.Contains(css, "@import") && !strings.Contains(css, "url(")
}

// Assemble returns only fixed paths. No model-controlled filename, credential,
// policy, dependency, migration, executable mode or workflow is accepted.
func Assemble(raw []byte) (artifacts.Bundle, error) {
	var v response
	if len(raw) == 0 || len(raw) > 128<<10 || !utf8.Valid(raw) || domain.Sensitive(raw) || domain.Strict(raw, &v) != nil {
		return nil, domain.ErrInvalid
	}
	if len(v.Go) > 12<<10 || !validateClient(v) {
		return nil, domain.ErrDenied
	}
	for _, s := range []string{v.Go, v.HTML, v.JS, v.CSS} {
		if domain.Sensitive([]byte(s)) || strings.IndexFunc(s, func(r rune) bool {
			return unicode.In(r, unicode.Cf) || unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t'
		}) != -1 {
			return nil, domain.ErrDenied
		}
	}
	goFile, e := source(v.Go)
	if e != nil {
		return nil, e
	}
	b := infrastructure()
	b["catalog.go"] = goFile
	for name, s := range map[string]string{"public/index.html": v.HTML, "public/app.js": v.JS, "public/theme.css": v.CSS} {
		b[name] = append(bytes.TrimSpace([]byte(s)), '\n')
	}
	return b, nil
}
