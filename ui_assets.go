package minka

import (
	"embed"
	"io/fs"
)

// The bundle has a source-controlled build marker, so a source-only checkout
// still compiles. The control plane reports UI availability only when the
// reviewed Nuxt build generated the index and CSP manifest.
//
//go:embed all:frontend/bundle
var uiBundle embed.FS

func ConsoleUI() (fs.FS, error) { return fs.Sub(uiBundle, "frontend/bundle") }
