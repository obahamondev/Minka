package console

import (
	"encoding/json"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"regexp"
	"strings"

	"github.com/obahamondev/Minka"
)

// HasUI reports whether the embedded console and CSP manifest loaded.
func (c *Server) HasUI() bool { return c.ui != nil }

type frontendBundle struct {
	files fs.FS
	html  []byte
	csp   string
}

var validCSPHash = regexp.MustCompile(`^'sha256-[A-Za-z0-9+/]{43}='$`)

// loadFrontend exposes only static files embedded at build time; a source-only
// binary retains its JSON capability endpoint rather than claiming a UI.
func loadFrontend() *frontendBundle {
	files, err := minka.ConsoleUI()
	if err != nil {
		return nil
	}
	html, err := fs.ReadFile(files, "index.html")
	if err != nil || len(html) == 0 {
		return nil
	}
	raw, err := fs.ReadFile(files, "csp.json")
	if err != nil {
		return nil
	}
	var mf struct {
		Version      int      `json:"version"`
		ScriptHashes []string `json:"scriptHashes"`
		StyleHashes  []string `json:"styleHashes"`
	}
	if json.Unmarshal(raw, &mf) != nil || mf.Version != 1 || len(mf.ScriptHashes) > 32 || len(mf.StyleHashes) > 32 {
		return nil
	}
	for _, list := range [][]string{mf.ScriptHashes, mf.StyleHashes} {
		for _, v := range list {
			if !validCSPHash.MatchString(v) {
				return nil
			}
		}
	}
	csp := "default-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'; connect-src 'self'; img-src 'self' data:; font-src 'self'; script-src 'self' " + strings.Join(mf.ScriptHashes, " ") + "; style-src 'self' " + strings.Join(mf.StyleHashes, " ") + "; worker-src 'self'; manifest-src 'self'"
	return &frontendBundle{files: files, html: html, csp: csp}
}

func (c *Server) consoleIndex(w http.ResponseWriter, r *http.Request) {
	if c.ui == nil {
		c.capabilities(w, r)
		return
	}
	// Explicit clients which request JSON keep capability discovery available.
	if strings.Contains(r.Header.Get("Accept"), "application/json") && !strings.Contains(r.Header.Get("Accept"), "text/html") {
		c.capabilities(w, r)
		return
	}
	w.Header().Set("Content-Security-Policy", c.ui.csp)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(c.ui.html)
}

func (c *Server) consoleAsset(w http.ResponseWriter, r *http.Request) {
	if c.ui == nil {
		http.NotFound(w, r)
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/")
	if !strings.HasPrefix(name, "_minka/") || !fs.ValidPath(name) || strings.Contains(name, "\\") {
		http.NotFound(w, r)
		return
	}
	ext := path.Ext(name)
	switch ext {
	case ".js", ".mjs", ".css", ".woff", ".woff2", ".json", ".svg", ".png", ".webp":
	default:
		http.NotFound(w, r)
		return
	}
	raw, e := fs.ReadFile(c.ui.files, name)
	if e != nil {
		http.NotFound(w, r)
		return
	}
	contentType := mime.TypeByExtension(ext)
	if ext == ".json" {
		contentType = "application/json"
	}
	if ext == ".js" || ext == ".mjs" {
		contentType = "text/javascript; charset=utf-8"
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	// A rollout or rollback must change the build pointer immediately.
	if name != "_minka/builds/latest.json" && name != "_minka/notices.json" {
		w.Header().Set("Cache-Control", "public, max-age=3600")
	}
	_, _ = w.Write(raw)
}
