package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/obahamondev/Minka/internal/telemetry"
)

func TestServiceReportRejectsIncompleteLimitsAndBreaches(t *testing.T) {
	const rev = "f27d68182493147ddc7e483fdcab8ba367814a4a"
	var buf bytes.Buffer
	w, e := telemetry.Observe(&buf, rev)
	if e != nil {
		t.Fatal(e)
	}
	h := w.Handler(http.HandlerFunc(func(out http.ResponseWriter, _ *http.Request) { out.WriteHeader(503) }))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/", nil))
	if w.Close() != nil {
		t.Fatal("seal")
	}
	for _, tc := range []struct {
		args  string
		match string
		fail  bool
	}{
		{"-min-success 1", "", true},
		{"-otlp -min-success 1 -p95-ms 1000 -error-bps 1", "", true},
		{"-min-success 1 -p95-ms 1000 -error-bps 1", `"state":"breach"`, true},
		{"", `"state":"measured"`, false},
		{"-otlp", `"resourceSpans"`, false},
	} {
		var out bytes.Buffer
		e := serviceReport(strings.Fields("-commit "+rev+" "+tc.args), bytes.NewReader(buf.Bytes()), &out)
		if (e != nil) != tc.fail || !strings.Contains(out.String(), tc.match) || (tc.match == "" && out.Len() != 0) {
			t.Fatal(tc.args, e, out.String())
		}
	}
}
