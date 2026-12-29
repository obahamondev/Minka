package console

import (
	"encoding/json"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func TestPackagedConsole(t *testing.T) {
	a := setup(t)
	root := httptest.NewRequest("GET", testOrigin+"/", nil)
	root.Header.Set("Accept", "text/html")
	w := httptest.NewRecorder()
	a.ServeHTTP(w, root)
	if a.ui == nil {
		t.Skip("source-only binary, generate frontend before UI acceptance")
	}
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") || !strings.Contains(w.Body.String(), "Minka") {
		t.Fatalf("UI index status %d", w.Code)
	}
	csp := w.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "script-src 'self'") || !strings.Contains(csp, "'sha256-") || strings.Contains(csp, "'unsafe-inline'") || strings.Contains(csp, "'unsafe-eval'") || !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Fatal("weak CSP", csp)
	}
	re := regexp.MustCompile(`src="(/_minka/[^\"]+\.js)"`)
	hit := re.FindStringSubmatch(w.Body.String())
	if len(hit) != 2 {
		t.Fatal("missing module asset")
	}
	asset := httptest.NewRecorder()
	a.ServeHTTP(asset, httptest.NewRequest("GET", testOrigin+hit[1], nil))
	if asset.Code != 200 || !strings.HasPrefix(asset.Header().Get("Content-Type"), "text/javascript") {
		t.Fatalf("module asset %d", asset.Code)
	}
	miss := httptest.NewRecorder()
	a.ServeHTTP(miss, httptest.NewRequest("GET", testOrigin+"/_minka/missing.js", nil))
	if miss.Code != 404 {
		t.Fatal("unknown asset was served")
	}
	// The UI does not relax the authenticated data boundary.
	u := client{installation: a}
	u.call(401, api+"/session", nil)
	cap := u.call(200, api+"/capabilities", nil)
	if cap["ui"] != true || cap["worker"] != false || cap["production"] != false {
		t.Fatal("invalid capability claims")
	}
	jr := httptest.NewRequest("GET", testOrigin+"/", nil)
	jr.Header.Set("Accept", "application/json")
	j := httptest.NewRecorder()
	a.ServeHTTP(j, jr)
	var obj object
	if json.Unmarshal(j.Body.Bytes(), &obj) != nil || obj["ui"] != true {
		t.Fatal("JSON discovery incompatible")
	}
}
