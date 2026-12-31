package telemetry

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/obahamondev/Minka/internal/domain"
)

const httpCommit = "a2ccff135a2d97eff2af8de2c168e0a3310f2432"

func TestHTTPWindowSanitizedStreamsAndLoss(t *testing.T) {
	var buf bytes.Buffer
	window, e := Observe(&buf, httpCommit)
	if e != nil {
		t.Fatal(e)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) })
	mux.HandleFunc("GET /api/v1/auth/{provider}/callback", func(w http.ResponseWriter, _ *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "private", Value: "test-confidential"})
		http.Error(w, "test-confidential", 401)
	})
	mux.HandleFunc("GET /api/v1/session", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("test-confidential")) })
	mux.HandleFunc("GET /api/v1/workspaces/{workspace}/projects/{project}/events", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Write([]byte("data: test-confidential\n\n"))
		if http.NewResponseController(w).Flush() != nil {
			t.Error("stream lost")
		}
	})
	h := window.Handler(mux)
	for _, path := range []string{"/healthz", "/readyz", "/api/v1/session", "/api/v1/auth/test-confidential/callback", "/api/v1/workspaces/test-confidential/projects/test-confidential/events", "/test-confidential"} {
		req := httptest.NewRequest("GET", path+"?code=test-confidential", nil)
		req.Header.Set("Cookie", "sid=test-confidential")
		req.Header.Set("Authorization", "Bearer test-confidential")
		req.Header.Set("traceparent", "test-confidential")
		dst := httptest.NewRecorder()
		h.ServeHTTP(dst, req)
		if len(dst.Header().Get("X-Minka-Trace")) != 32 {
			t.Fatal("no correlation")
		}
		if strings.HasSuffix(path, "events") && !dst.Flushed {
			t.Fatal("unflushed event")
		}
	}
	if window.Close() != nil {
		t.Fatal("seal")
	}
	input := buf.Bytes()
	w, e := ReadHTTP(bytes.NewReader(input), httpCommit, "")
	if e != nil {
		t.Fatal(e)
	}
	r, e := w.Report(&Objectives{1, 5000, 0})
	if e != nil || r.Responses != 6 || r.Streams != 1 || r.Denied != 1 || r.Successful != 1 || r.State != "within_sample_limits" || !domain.Digest(r.Digest) {
		t.Fatalf("%+v %v", r, e)
	}
	if _, err := ReadHTTP(bytes.NewReader(input), httpCommit, r.Digest); err != nil {
		t.Fatal(err)
	}
	var spans bytes.Buffer
	if w.WriteOTLP(&spans) != nil || bytes.Contains(input, []byte("confidential")) || strings.Contains(spans.String(), "confidential") {
		t.Fatal("raw request or response escaped")
	}
	lines := strings.Split(strings.TrimSpace(spans.String()), "\n")
	if len(lines) != 6 {
		t.Fatal(len(lines))
	}
	for _, s := range lines {
		if !json.Valid([]byte(s)) || !strings.Contains(s, `"resourceSpans"`) || !strings.Contains(s, httpCommit) {
			t.Fatal("invalid OTLP envelope")
		}
	}
	changed := bytes.Replace(input, []byte(`"status":401`), []byte(`"status":200`), 1)
	for _, bad := range [][]byte{changed, input[:len(input)-2], append(bytes.Clone(input), '\n'), bytes.Replace(input, []byte(`"dropped":0`), []byte(`"dropped":1`), 1)} {
		if _, err := ReadHTTP(bytes.NewReader(bad), httpCommit, ""); err == nil {
			t.Fatal("incomplete or modified window accepted")
		}
	}
	if _, err := ReadHTTP(bytes.NewReader(input), strings.Repeat("1", 40), ""); err == nil {
		t.Fatal("wrong commit accepted")
	}
	if _, err := ReadHTTP(bytes.NewReader(input), httpCommit, "sha256:"+strings.Repeat("a", 64)); err == nil {
		t.Fatal("wrong pin")
	}
}

func TestHTTPObjectivesDoNotHideFailures(t *testing.T) {
	w := Window{}
	limits := &Objectives{20, 10, 0}
	if r, _ := w.Report(limits); r.State != "insufficient" || r.P95Micros != nil || r.ErrorBPS != nil {
		t.Fatal("missing telemetry counted as zero")
	}
	w.rows = []response{{Route: "health", Code: 200}, {Route: "readiness", Code: 200}, {Route: "events", Code: 200, Duration: 1e12}, {Route: "asset", Code: 200, Duration: 1e12}, {Route: "tracker", Code: 429}}
	for i := range 20 {
		w.rows = append(w.rows, response{Route: "ticket", Code: 200, Duration: int64(i+1) * 1e6})
	}
	r, _ := w.Report(limits)
	if r.State != "breach" || *r.P95Micros != 19000 || r.Throttled != 1 || r.Successful != 20 {
		t.Fatalf("%+v", r)
	}
	w.rows = append(w.rows, response{Route: "tracker", Code: 502}, response{Route: "control", Code: 200, Interrupted: true})
	limits.P95Millis = 19
	r, _ = w.Report(limits)
	if r.State != "breach" || *r.ErrorBPS != 910 || r.Errors != 2 {
		t.Fatal("masked HTTP error")
	}
	w.rows[1].Code = 503
	limits.ErrorsBPS = 1000
	if r, _ := w.Report(limits); r.FailedProbes != 1 || r.State != "breach" {
		t.Fatal("failed probe ignored")
	}
}

func TestHTTPShutdownDoesNotIssuePartialEvidence(t *testing.T) {
	var b bytes.Buffer
	w, _ := Observe(&b, httpCommit)
	entered, done := make(chan struct{}), make(chan struct{})
	h := w.Handler(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { close(entered); <-done }))
	var wg sync.WaitGroup
	wg.Go(func() { h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil)) })
	<-entered
	if w.Close() == nil {
		t.Fatal("closed while request active")
	}
	close(done)
	wg.Wait()
	if _, e := ReadHTTP(&b, httpCommit, ""); e == nil {
		t.Fatal("partial report")
	}
}
