package telemetry

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
)

type Window struct {
	start  header
	end    seal
	rows   []response
	digest string
}

func exactLine(line []byte, v any) bool {
	if json.Unmarshal(line, v) != nil {
		return false
	}
	canonical, err := json.Marshal(v)
	return err == nil && bytes.Equal(line, append(canonical, '\n'))
}
func validResponse(r response) bool {
	if len(r.ID) != 32 || strings.ToLower(r.ID) != r.ID || r.ID == strings.Repeat("0", 32) {
		return false
	}
	if _, err := hex.DecodeString(r.ID); err != nil {
		return false
	}
	switch r.Route {
	case "health", "readiness", "events", "asset", "session", "tracker", "review", "design", "ticket", "control", "unmatched":
	default:
		return false
	}
	switch r.Method {
	case "GET", "HEAD", "POST", "other":
	default:
		return false
	}
	return r.Code >= 200 && r.Code < 600 && r.Duration >= 0 && (r.Observation == "" || domain.Digest(r.Observation))
}

// ReadHTTP verifies the whole window before returning any spans. The body
// checksum detects loss or corruption. An external digest pins exact bytes.
func ReadHTTP(in io.Reader, commit, pin string) (*Window, error) {
	if !domain.SHA(commit) || (pin != "" && !domain.Digest(pin)) {
		return nil, domain.ErrInvalid
	}
	var w Window
	input := bufio.NewReaderSize(in, 1024)
	sum := sha256.New()
	line, err := input.ReadSlice('\n')
	if err != nil || !exactLine(line, &w.start) || w.start.Format != httpFormat || w.start.Start <= 0 || w.start.Commit != commit {
		return nil, errWindow
	}
	sum.Write(line)
	seen := make(map[string]bool)
	for {
		line, err = input.ReadSlice('\n')
		if err != nil {
			return nil, errWindow
		}
		var r response
		if !exactLine(line, &r) {
			if !exactLine(line, &w.end) || w.end.Dropped != 0 || w.end.Responses != len(w.rows) || w.end.Finish < w.start.Start ||
				w.end.Digest != "sha256:"+hex.EncodeToString(sum.Sum(nil)) {
				return nil, errWindow
			}
			sum.Write(line)
			w.digest = "sha256:" + hex.EncodeToString(sum.Sum(nil))
			if pin != "" && pin != w.digest {
				return nil, errWindow
			}
			if _, err = input.ReadByte(); err != io.EOF {
				return nil, errWindow
			}
			for _, item := range w.rows {
				if item.Start > w.end.Finish || item.Duration > w.end.Finish-item.Start {
					return nil, errWindow
				}
			}
			return &w, nil
		}
		if len(w.rows) == maxResponses || !validResponse(r) || seen[r.ID] || r.Start < w.start.Start {
			return nil, errWindow
		}
		seen[r.ID] = true
		sum.Write(line)
		w.rows = append(w.rows, r)
	}
}

type Objectives struct {
	MinResponses int `json:"min_successful_api_responses"`
	P95Millis    int `json:"max_p95_ms"`
	ErrorsBPS    int `json:"max_error_bps"`
}

type ServiceReport struct {
	LocalLoginFailures map[string]int `json:"local_login_failures,omitempty"`

	Commit       string      `json:"commit"`
	Digest       string      `json:"digest"`
	Start        string      `json:"opened_utc"`
	End          string      `json:"closed_utc"`
	Responses    int         `json:"responses"`
	Health       int         `json:"health_checks"`
	Ready        int         `json:"readiness_checks"`
	FailedProbes int         `json:"failed_probes"`
	Streams      int         `json:"streams"`
	Successful   int         `json:"successful_api_responses"`
	Denied       int         `json:"unauthorized_or_forbidden"`
	Throttled    int         `json:"rate_limited"`
	Errors       int         `json:"service_errors"`
	P95Micros    *int64      `json:"api_p95_us"`
	ErrorBPS     *int        `json:"service_error_bps_ceiling"`
	Limits       *Objectives `json:"objectives"`
	State        string      `json:"state"`
	Alerts       []string    `json:"alerts"`
}

func (w *Window) Report(limits *Objectives) (ServiceReport, error) {
	if limits != nil && (limits.MinResponses < 1 || limits.MinResponses > maxResponses || limits.P95Millis <= 0 || limits.P95Millis > 86_400_000 || limits.ErrorsBPS < 0 || limits.ErrorsBPS > 10000) {
		return ServiceReport{}, domain.ErrInvalid
	}
	stamp := func(n int64) string { return time.Unix(0, n).UTC().Format(time.RFC3339Nano) }
	report := ServiceReport{Commit: w.start.Commit, Digest: w.digest, Start: stamp(w.start.Start), End: stamp(w.end.Finish), Responses: len(w.rows), Limits: limits, Alerts: []string{}, State: "measured"}
	var latencies []int64
	for _, r := range w.rows {
		if r.Code == 401 || r.Code == 403 {
			report.Denied++
		}
		// Only an observed denial with a known stage is counted. Legacy
		// 401s remain unattributed. Never infer a cause from elapsed time.
		if r.Route == "session" && r.Method == "POST" && r.Code == 401 && !r.Interrupted && r.Observation != "" {
			for _, stage := range []string{"invalid_request", "audit_read", "account_read", "credential_check", "session_commit"} {
				if r.Observation == domain.Key("http.observation.v1", r.ID, domain.Key("console.login.failure.v1", stage)) {
					if report.LocalLoginFailures == nil {
						report.LocalLoginFailures = map[string]int{}
					}
					report.LocalLoginFailures[stage]++
					break
				}
			}
		}
		if r.Code == 429 {
			report.Throttled++
		}
		switch r.Route {
		case "health", "readiness":
			if r.Route == "health" {
				report.Health++
			} else {
				report.Ready++
			}
			if r.Code != 200 || r.Interrupted {
				report.FailedProbes++
			}
			continue
		case "events":
			if r.Code == 200 {
				report.Streams++
			}
		}
		switch {
		case r.Code >= 500 || r.Interrupted:
			report.Errors++
		case r.Code < 400 && r.Route != "asset" && r.Route != "events" && r.Route != "unmatched":
			report.Successful++
			latencies = append(latencies, r.Duration)
		}
	}
	if n := len(latencies); n != 0 {
		slices.Sort(latencies)
		// Nearest rank. Always round up when comparing to operator limits.
		ns := latencies[(n*95+99)/100-1]
		us := ns / 1000
		if ns%1000 != 0 {
			us++
		}
		report.P95Micros = &us
	}
	if n := report.Successful + report.Errors; n > 0 {
		rate := (report.Errors*10000 + n - 1) / n
		report.ErrorBPS = &rate
	}
	if report.FailedProbes > 0 {
		report.Alerts = append(report.Alerts, "probe_failed")
	}
	if report.Throttled > 0 {
		report.Alerts = append(report.Alerts, "throttled")
	}
	if limits != nil {
		report.State = "within_sample_limits"
		if report.Health == 0 || report.Ready == 0 || report.Successful < limits.MinResponses {
			report.State = "insufficient"
			report.Alerts = append(report.Alerts, "missing_samples")
		}
		if report.FailedProbes > 0 {
			report.State = "breach"
		}
		if report.P95Micros != nil && *report.P95Micros > int64(limits.P95Millis)*1000 {
			report.State = "breach"
			report.Alerts = append(report.Alerts, "latency")
		}
		if report.ErrorBPS != nil && *report.ErrorBPS > limits.ErrorsBPS {
			report.State = "breach"
			report.Alerts = append(report.Alerts, "error_rate")
		}
	}
	return report, nil
}

// WriteOTLP emits a sequence of OTLP/HTTP JSON export requests. No collector,
// credentials or network transport are installed by this command.
func (w *Window) WriteOTLP(out io.Writer) error {
	enc := json.NewEncoder(out)
	for _, r := range w.rows {
		code := 0
		if r.Code >= 500 || r.Interrupted {
			code = 2
		}
		attrs := []obj{attr("minka.route", r.Route), attr("http.request.method", r.Method), number("http.response.status_code", int64(r.Code))}
		if r.Interrupted {
			attrs = append(attrs, attr("error.type", "interrupted"))
		}
		span := obj{"traceId": r.ID, "spanId": domain.Key(r.ID, "console")[7:23], "name": "minka.http." + r.Route, "kind": 2,
			"startTimeUnixNano": strconv.FormatInt(r.Start, 10), "endTimeUnixNano": strconv.FormatInt(r.Start+r.Duration, 10),
			"attributes": attrs, "status": obj{"code": code}}
		if err := enc.Encode(obj{"resourceSpans": []obj{{"resource": obj{"attributes": []obj{attr("service.name", "minka"), attr("service.version", w.start.Commit)}},
			"scopeSpans": []obj{{"scope": obj{"name": "minka.http"}, "spans": []obj{span}}}}}}); err != nil {
			return err
		}
	}
	return nil
}
