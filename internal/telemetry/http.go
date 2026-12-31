package telemetry

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
)

// A window is bounded, local and opt-in. Only the server can assign trace IDs.
// Preserve neither URLs, path parameters, network identities nor provider data.
const maxResponses = 100_000
const httpFormat = "minka.http.v1"

type header struct {
	Format string `json:"format"`
	Commit string `json:"commit"`
	Start  int64  `json:"start_ns"`
}

type response struct {
	ID          string `json:"trace_id"`
	Route       string `json:"route"`
	Method      string `json:"method"`
	Code        int    `json:"status"`
	Start       int64  `json:"start_ns"`
	Duration    int64  `json:"elapsed_ns"`
	Interrupted bool   `json:"interrupted,omitempty"`
	Observation string `json:"observation,omitempty"`
}

type seal struct {
	Finish    int64  `json:"finish_ns"`
	Responses int    `json:"responses"`
	Dropped   int    `json:"dropped"`
	Digest    string `json:"body_digest"`
}

// HTTPWindow has one writer. Saturation invalidates the window instead of
// blocking the control plane, suppressing an HTTP response or loosening policy.
type HTTPWindow struct {
	zero            time.Time
	mu              sync.Mutex
	queue           chan response
	stopped         chan struct{}
	active, dropped int
	closed          bool
	err             error
}

var errWindow = errors.New("incomplete or invalid HTTP observation window")

func Observe(out io.Writer, commit string) (*HTTPWindow, error) {
	if !domain.SHA(commit) {
		return nil, domain.ErrInvalid
	}
	w := &HTTPWindow{zero: time.Now(), queue: make(chan response, 256), stopped: make(chan struct{})}
	digest := sha256.New()
	lines := json.NewEncoder(io.MultiWriter(out, digest))
	if lines.Encode(header{httpFormat, commit, w.zero.UnixNano()}) != nil {
		return nil, errWindow
	}
	go func() {
		defer close(w.stopped)
		var n, excess int
		for r := range w.queue {
			if n == maxResponses {
				excess++
				continue
			}
			if lines.Encode(r) != nil {
				w.err = errWindow
				return
			}
			n++
		}
		// Close sets the final counters before closing the channel.
		last := seal{w.zero.Add(time.Since(w.zero)).UnixNano(), n, w.dropped + excess, "sha256:" + hex.EncodeToString(digest.Sum(nil))}
		if json.NewEncoder(out).Encode(last) != nil || last.Dropped != 0 {
			w.err = errWindow
		}
	}()
	return w, nil
}

func (w *HTTPWindow) Close() error {
	w.mu.Lock()
	if !w.closed {
		w.closed = true
		w.dropped += w.active
		close(w.queue)
	}
	w.mu.Unlock()
	<-w.stopped
	return w.err
}

type statusWriter struct {
	http.ResponseWriter
	code   int
	failed bool
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *statusWriter) WriteHeader(code int) {
	if w.code == 0 && code >= 200 {
		w.code = code
	}
	w.ResponseWriter.WriteHeader(code)
}
func (w *statusWriter) Write(b []byte) (int, error) {
	if w.code == 0 {
		w.code = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(b)
	if err != nil {
		w.failed = true
	}
	return n, err
}

func route(pattern string) string {
	// Only constants go to disk, even for an unmatched or hostile request.
	switch pattern {
	case "GET /healthz":
		return "health"
	case "GET /readyz":
		return "readiness"
	case "GET /api/v1/workspaces/{workspace}/projects/{project}/events":
		return "events"
	case "GET /{$}", "GET /favicon.svg", "GET /_minka/{asset...}":
		return "asset"
	}
	switch {
	case strings.Contains(pattern, "/api/v1/auth/"), strings.HasSuffix(pattern, "/session"):
		return "session"
	case strings.Contains(pattern, "/tracker/"), strings.HasSuffix(pattern, "/connection"):
		return "tracker"
	case strings.Contains(pattern, "/inbox"), strings.Contains(pattern, "/guardrails"), strings.HasSuffix(pattern, "/decision"):
		return "review"
	case strings.Contains(pattern, "/design"):
		return "design"
	case strings.Contains(pattern, "/tickets"):
		return "ticket"
	case strings.Contains(pattern, "/api/v1/"):
		return "control"
	default:
		return "unmatched"
	}
}

type sampleKey struct{}

// Bind records a one-way, per-response reference to a committed local
// observation. Never use a request parameter or a provider-supplied value
// as a reference. The reference is intentionally absent from OTLP output.
func Bind(ctx context.Context, commitment string) {
	if r, ok := ctx.Value(sampleKey{}).(*response); ok && domain.Digest(commitment) {
		r.Observation = domain.Key("http.observation.v1", r.ID, commitment)
	}
}

func (w *Window) Observed(commitment string) bool {
	if !domain.Digest(commitment) {
		return false
	}
	for _, r := range w.rows {
		if r.Observation != "" && r.Code >= 200 && r.Code < 400 && !r.Interrupted && r.Observation == domain.Key("http.observation.v1", r.ID, commitment) {
			return true
		}
	}
	return false
}

// TrackerResult requires an exact response class even when a deliberate
// conflict is the intended result. It cannot credit a generic 409 response.
func (w *Window) TrackerResult(commitment string, status int) bool {
	if !domain.Digest(commitment) || (status != 200 && status != 409) {
		return false
	}
	for _, r := range w.rows {
		if r.Route == "tracker" && r.Method == "POST" && r.Code == status && !r.Interrupted &&
			r.Observation == domain.Key("http.observation.v1", r.ID, commitment) {
			return true
		}
	}
	return false
}

func (w *HTTPWindow) Handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(dst http.ResponseWriter, r *http.Request) {
		w.mu.Lock()
		if w.closed {
			w.mu.Unlock()
			next.ServeHTTP(dst, r)
			return
		}
		w.active++
		w.mu.Unlock()
		start := time.Since(w.zero)
		var id [16]byte
		rand.Read(id[:])
		sample := response{ID: hex.EncodeToString(id[:]), Method: r.Method, Start: w.zero.Add(start).UnixNano()}
		switch sample.Method {
		case "GET", "HEAD", "POST":
		default:
			sample.Method = "other"
		}
		r = r.WithContext(context.WithValue(r.Context(), sampleKey{}, &sample))
		dst.Header().Set("X-Minka-Trace", sample.ID)
		s := &statusWriter{ResponseWriter: dst}
		returned := false
		defer func() {
			sample.Duration = int64(time.Since(w.zero) - start)
			sample.Route = route(r.Pattern)
			sample.Code = s.code
			sample.Interrupted = !returned || s.failed
			if sample.Code == 0 {
				sample.Code = 200
				if !returned {
					sample.Code = 500
				}
			}
			w.mu.Lock()
			defer w.mu.Unlock()
			w.active--
			if w.closed {
				return
			}
			select {
			case w.queue <- sample:
			default:
				w.dropped++
			}
		}()
		next.ServeHTTP(s, r)
		returned = true
	})
}
