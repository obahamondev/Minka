package console

import (
	"crypto/tls"
	"encoding/json"
	"io/fs"
	"net/http"
	"os"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
)

// LocalAssets exposes only the same compiled shell and CSP as the console.
// It does not initialize the control-plane store or its provider endpoints.
func LocalAssets(revision string) (http.Handler, error) {
	ui := loadFrontend()
	if ui == nil || !domain.SHA(revision) {
		return nil, domain.ErrInvalid
	}
	raw, err := fs.ReadFile(ui.files, "_minka/builds/latest.json")
	var build struct {
		ID string `json:"id"`
	}
	if err != nil || json.Unmarshal(raw, &build) != nil || build.ID != revision {
		return nil, domain.ErrStale
	}
	assets := &Server{ui: ui}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /local", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", ui.csp)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(ui.html)
	})
	mux.HandleFunc("GET /_minka/{asset...}", assets.consoleAsset)
	return mux, nil
}

// The Mac shell pins this launch's exact leaf in its process only.
func EphemeralLoopbackTLS() (tls.Certificate, error) {
	root, err := os.MkdirTemp("", "minka-leaf-")
	if err != nil {
		return tls.Certificate{}, err
	}
	defer os.RemoveAll(root)
	pair, _, err := (&Store{root: root, now: time.Now}).LoopbackTLS()
	return pair, err
}
