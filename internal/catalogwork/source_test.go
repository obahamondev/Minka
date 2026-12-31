package catalogwork

import (
	"bytes"
	"encoding/json"
	"github.com/obahamondev/Minka/internal/catalogspec"
	"github.com/obahamondev/Minka/internal/domain"
	"slices"
	"strings"
	"testing"
)

// Inert input for the parser, intentionally not a runnable application.
func parserInput() response {
	return response{
		Go: `package main
func catalog(in Request, db Store)(Result,error) {
	switch in.Action {
	case "list": v,e:=db.List(); if e!=nil {return Result{},e}; return Result{Items:v},e
	case "create": v,e:=db.Create(in.Name,in.Description);return Result{Item:v},e
	case "get": v,e:=db.Get(in.ID);return Result{Item:v},e
	case "update": v,e:=db.Update(in.ID,in.Name,in.Description);return Result{Item:v},e
	case "upload": return Result{},db.Upload(in.ID,in.File)
	case "download": v,e:=db.Download(in.ID);return Result{File:v},e
	default: return Result{}, ErrInvalid
	}
}`,
		HTML: `<html><title>Catalog parser test</title><link href="/theme.css" rel="stylesheet"><body><a href="/login">Sign in</a><script defer src="/app.js"></script></body></html>`,
		JS:   `const parserTest="fetch /api/catalog /api/logout /file FormData PATCH POST textContent";`,
		CSS:  `body { color: #102030; background: white; }`,
	}
}

func TestCatalogAssemblyHasExactlyReviewedPaths(t *testing.T) {
	if len(Paths()) != 11 || !slices.IsSorted(Paths()) || !domain.Digest(Policy()) || !json.Valid(Schema()) || domain.Sensitive([]byte(Task+catalogspec.Prompt)) {
		t.Fatal("invalid contract or structured-turn prompt")
	}
	before := Policy()
	trusted := Infrastructure()
	if len(trusted) != 7 {
		t.Fatal(len(trusted))
	}
	raw, _ := json.Marshal(parserInput())
	b, e := Assemble(raw)
	if e != nil || len(b) != 11 {
		t.Fatal(e, len(b))
	}
	for _, p := range Paths() {
		if len(b[p]) == 0 || !domain.Digest(Digests(b)[p]) {
			t.Fatal(p)
		}
		if pinned, ok := trusted[p]; ok && !bytes.Equal(b[p], pinned) {
			t.Fatal("changed trusted file", p)
		}
	}
	trusted["main.go"][0] = '!'
	b["supabase/migrations/20261229063118_catalog_items.sql"][0] = '!'
	if before != Policy() {
		t.Fatal("mutation changed trusted inputs")
	}
}
func TestCatalogAssemblyRejectsExtraAuthority(t *testing.T) {
	cases := map[string]func(*response){
		"import":     func(v *response) { v.Go = strings.Replace(v.Go, "package main", "package main; import \"os\"", 1) },
		"loop":       func(v *response) { v.Go = strings.Replace(v.Go, "switch", "for{};switch", 1) },
		"delegate":   func(v *response) { v.Go = strings.Replace(v.Go, "db.List()", "fetch()", 1) },
		"arithmetic": func(v *response) { v.Go = strings.Replace(v.Go, "in.ID", "in.ID+in.Name", 1) },
		"duplicate write": func(v *response) {
			v.Go = strings.Replace(v.Go, "v,e:=db.Create", "db.Create(in.Name,in.Description);v,e:=db.Create", 1)
		},
		"external":           func(v *response) { v.HTML += `<img src="//external.invalid">` },
		"credential field":   func(v *response) { v.HTML += `<input type="password">` },
		"event handler":      func(v *response) { v.HTML += `<button onclick="go()">x</button>` },
		"inline script":      func(v *response) { v.HTML += `<script>go()</script>` },
		"cookie":             func(v *response) { v.JS += `document.cookie` },
		"storage":            func(v *response) { v.JS += `window.localStorage` },
		"untrusted markup":   func(v *response) { v.JS += `node.innerHTML = value` },
		"remote font":        func(v *response) { v.CSS += `body{background:url('/api/catalog')}` },
		"direction override": func(v *response) { v.Go += "\u202e" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			v := parserInput()
			mutate(&v)
			raw, _ := json.Marshal(v)
			if b, e := Assemble(raw); e == nil || b != nil {
				t.Fatal("unsafe input accepted")
			}
		})
	}
	v, _ := json.Marshal(parserInput())
	for _, extra := range []string{`"go":"replacement"`, `"path":"extra.sql"`} {
		if _, e := Assemble(append([]byte("{"+extra+","), v[1:]...)); e == nil {
			t.Fatal("unreviewed input accepted")
		}
	}
}
