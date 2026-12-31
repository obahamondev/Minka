package localrun

import (
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/obahamondev/Minka"
	"github.com/obahamondev/Minka/internal/domain"
)

const prefix = "/api/v1/local/"
const cookie = "__Host-minka-rehearsal"
const sessionTTL = 2 * time.Hour

type session struct {
	Role    string `json:"role"`
	CSRF    string `json:"csrf"`
	Expires int64  `json:"expires"`
	done    chan struct{}
}
type web struct {
	e        *engine
	assets   http.Handler
	host     string
	mu       sync.Mutex
	grants   map[string]string
	deadline time.Time
	sessions map[string]session
	streams  chan struct{}
	requests chan struct{}
}

func newWeb(e *engine, assets http.Handler, host, first, second string) *web {
	return &web{e: e, assets: assets, host: host, grants: map[string]string{domain.Hash([]byte(first)): creator, domain.Hash([]byte(second)): reviewer},
		deadline: time.Now().Add(90 * time.Second), sessions: map[string]session{}, streams: make(chan struct{}, 8), requests: make(chan struct{}, 12)}
}
func send(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
func reject(w http.ResponseWriter, err error) {
	code, key := 500, "internal"
	switch {
	case errors.Is(err, domain.ErrDenied):
		code, key = 403, "denied"
	case errors.Is(err, domain.ErrInvalid):
		code, key = 400, "invalid"
	case errors.Is(err, domain.ErrStale):
		code, key = 409, "stale"
	case errors.Is(err, domain.ErrConflict):
		code, key = 409, "conflict"
	case errors.Is(err, domain.ErrBusy):
		code, key = 409, "busy"
	case errors.Is(err, domain.ErrWait):
		code, key = 409, "pending"
	case errors.Is(err, domain.ErrBudget):
		code, key = 429, "limit"
	case errors.Is(err, domain.ErrCorrupt):
		code, key = 422, "integrity"
	case errors.Is(err, domain.ErrUnknown):
		code, key = 503, "reconcile"
	case errors.Is(err, sql.ErrNoRows):
		code, key = 404, "missing"
	}
	send(w, code, map[string]string{"error": key})
}

func (wb *web) consume(w http.ResponseWriter, r *http.Request) bool {
	wb.mu.Lock()
	defer wb.mu.Unlock()
	token := r.Header.Get("X-Minka-Launch")
	k := domain.Hash([]byte(token))
	actor, ok := wb.grants[k]
	if !ok || len(token) != 48 || len(r.Header.Values("X-Minka-Launch")) != 1 || time.Now().After(wb.deadline) || r.Method != "GET" || r.URL.Path != "/local" || r.Header.Get("Cookie") != "" {
		return false
	}
	delete(wb.grants, k)
	secret := nonce()
	s := session{Role: actor, CSRF: nonce(), Expires: time.Now().Add(sessionTTL).UnixMilli(), done: make(chan struct{})}
	wb.sessions[domain.Hash([]byte(secret))] = s
	http.SetCookie(w, &http.Cookie{Name: cookie, Value: secret, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	return true
}
func (wb *web) verify(r *http.Request) (session, string, bool) {
	wb.mu.Lock()
	defer wb.mu.Unlock()
	c := r.CookiesNamed(cookie)
	if len(c) != 1 || len(c[0].Value) != 48 {
		return session{}, "", false
	}
	k := domain.Hash([]byte(c[0].Value))
	s, ok := wb.sessions[k]
	if ok && time.Now().UnixMilli() >= s.Expires {
		delete(wb.sessions, k)
		close(s.done)
		ok = false
	}
	return s, k, ok
}
func (wb *web) logout(w http.ResponseWriter, k string) {
	wb.mu.Lock()
	defer wb.mu.Unlock()
	var err error
	if s, ok := wb.sessions[k]; ok {
		if s.Role == reviewer {
			err = wb.e.withdrawWaiting()
		}
		delete(wb.sessions, k)
		close(s.done)
	}
	http.SetCookie(w, &http.Cookie{Name: cookie, Value: "", Path: "/", MaxAge: -1, Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	if err != nil {
		reject(w, err)
		return
	}
	send(w, 200, map[string]bool{"revoked": true})
}

func (wb *web) direct(r *http.Request) bool {
	if r.TLS == nil || r.Host != wb.host || r.URL.IsAbs() || r.URL.RawPath != "" || r.URL.ForceQuery || r.URL.RawQuery != "" || r.URL.Path == "" ||
		strings.Contains(r.URL.Path, "..") || strings.Contains(r.URL.Path, "//") || strings.ContainsAny(r.URL.Path, "\\%") ||
		(r.Method != "GET" && r.Method != "POST") || r.Method == "GET" && r.ContentLength != 0 {
		return false
	}
	for name := range r.Header {
		name = strings.ToLower(name)
		if name == "forwarded" || strings.HasPrefix(name, "x-forwarded") || name == "x-real-ip" || name == "authorization" {
			return false
		}
	}
	origin := "https://" + wb.host
	if values := r.Header.Values("Origin"); len(values) > 1 || len(values) == 1 && values[0] != origin || r.Method == "POST" && len(values) != 1 {
		return false
	}
	site := r.Header.Get("Sec-Fetch-Site")
	return site == "" || site == "same-origin" || site == "none"
}
func (wb *web) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; base-uri 'none'")
	w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
	if !wb.direct(r) {
		reject(w, domain.ErrDenied)
		return
	}
	path := r.URL.Path
	if len(r.Header.Values("X-Minka-Launch")) > 0 {
		if !wb.consume(w, r) {
			reject(w, domain.ErrDenied)
			return
		}
		wb.assets.ServeHTTP(w, r)
		return
	}
	if r.Method == "GET" && path == "/favicon.svg" {
		w.Header().Set("Content-Type", "image/svg+xml")
		io.WriteString(w, minka.Favicon())
		return
	}
	s, k, ok := wb.verify(r)
	if !ok {
		send(w, 401, map[string]string{"error": "session"})
		return
	}
	if r.Method == "GET" && (path == "/local" || strings.HasPrefix(path, "/_minka/")) {
		wb.assets.ServeHTTP(w, r)
		return
	}
	p := wb.e.j.profile
	if r.Method == "GET" && path == prefix+"session" {
		send(w, 200, map[string]any{"session": s, "profile": p, "usage": usage(), "mode": "local-template", "runtime": "template", "gates": map[string]string{
			"codex": "approval_required", "docker": "not_enabled", "production": "blocked", "worker": "disabled", "providers": "not_connected"}})
		return
	}
	scope := prefix + p.Workspace + "/"
	if !strings.HasPrefix(path, scope) {
		reject(w, sql.ErrNoRows)
		return
	}
	route := strings.TrimPrefix(path, scope)
	if r.Method == "GET" && strings.HasPrefix(route, "events/") {
		wb.stream(w, r, s, strings.TrimPrefix(route, "events/"))
		return
	}
	select {
	case wb.requests <- struct{}{}:
		defer func() { <-wb.requests }()
	default:
		reject(w, domain.ErrBusy)
		return
	}
	if r.Method == "GET" {
		wb.read(w, r, s, route)
		return
	}
	typ, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || typ != "application/json" || len(r.Header.Values("X-Minka-CSRF")) != 1 || subtle.ConstantTimeCompare([]byte(s.CSRF), []byte(r.Header.Get("X-Minka-CSRF"))) != 1 {
		reject(w, domain.ErrDenied)
		return
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
	if err != nil {
		reject(w, domain.ErrInvalid)
		return
	}
	switch route {
	case "logout":
		if string(b) != "{}" {
			reject(w, domain.ErrInvalid)
			return
		}
		wb.logout(w, k)
	case "preview":
		if s.Role != creator {
			reject(w, domain.ErrDenied)
			return
		}
		var d struct {
			Draft
			Origin *Origin `json:"origin,omitempty"`
		}
		if domain.Strict(b, &d) != nil {
			reject(w, domain.ErrInvalid)
			return
		}
		if d.Origin != nil {
			src, err := wb.e.j.source(wb.e.j.db, d.Origin.Provider, time.Now().UnixMilli())
			if err != nil {
				reject(w, err)
				return
			}
			if err = src.current(d.Origin, d.Draft, time.Now().UnixMilli()); err != nil {
				reject(w, err)
				return
			}
		}
		v, err := d.Draft.fromSource(p, d.Origin)
		if err != nil {
			reject(w, err)
			return
		}
		send(w, 200, v)
	case "sources":
		var a SourceCommand
		if domain.Strict(b, &a) != nil {
			reject(w, domain.ErrInvalid)
			return
		}
		wb.mu.Lock()
		current, ok := wb.sessions[k]
		if !ok || current.done != s.done || time.Now().UnixMilli() >= current.Expires {
			wb.mu.Unlock()
			reject(w, domain.ErrDenied)
			return
		}
		result, err := wb.e.sourceAction(r.Context(), s.Role, a, time.Now().UnixMilli())
		wb.mu.Unlock()
		if err != nil {
			reject(w, err)
			return
		}
		send(w, 200, result)
	case "commands":
		var a Command
		if domain.Strict(b, &a) != nil {
			reject(w, domain.ErrInvalid)
			return
		}
		// Serialize revocation with dispatch. A request waiting on its body or the
		// journal cannot use a grant removed while it was in flight.
		wb.mu.Lock()
		current, present := wb.sessions[k]
		if !present || current.done != s.done || time.Now().UnixMilli() >= current.Expires || (a.Action == "enqueue" && a.Expires > current.Expires) {
			wb.mu.Unlock()
			reject(w, domain.ErrDenied)
			return
		}
		result, err := wb.e.submit(r.Context(), s.Role, a)
		wb.mu.Unlock()
		if err != nil {
			reject(w, err)
			return
		}
		send(w, 200, result)
	default:
		reject(w, sql.ErrNoRows)
	}
}

func (wb *web) read(w http.ResponseWriter, r *http.Request, s session, route string) {
	j := wb.e.j
	parts := strings.Split(route, "/")
	switch {
	case route == "snapshot":
		snap, err := wb.e.snapshot(r.Context())
		if err != nil {
			reject(w, err)
			return
		}
		send(w, 200, snap)
	case len(parts) == 2 && parts[0] == "deliveries":
		id, _, err := j.delivery(j.db, s.Role, parts[1])
		if err != nil {
			reject(w, err)
			return
		}
		send(w, 200, Result{id, true})
	case len(parts) == 2 && parts[0] == "source-deliveries":
		if s.Role != creator || !keyPattern.MatchString(parts[1]) {
			reject(w, domain.ErrDenied)
			return
		}
		var outcome string
		if err := j.db.QueryRowContext(r.Context(), "SELECT outcome FROM source_deliveries WHERE k=?", parts[1]).Scan(&outcome); err != nil {
			reject(w, err)
			return
		}
		send(w, 200, SourceResult{true, outcome})
	case (len(parts) == 2 || len(parts) == 3) && parts[0] == "tickets":
		v := 0
		if len(parts) == 3 {
			v, _ = strconv.Atoi(parts[2])
			if v < 1 {
				reject(w, domain.ErrInvalid)
				return
			}
		}
		entry, err := j.entry(r.Context(), parts[1], v)
		if err != nil {
			reject(w, err)
			return
		}
		send(w, 200, entry)
	case len(parts) == 5 && parts[0] == "artifacts":
		version, _ := strconv.Atoi(parts[2])
		data, err := j.download(r.Context(), parts[1], version, parts[3], parts[4])
		if err != nil {
			reject(w, err)
			return
		}
		typ := "application/zip"
		if parts[4] == "evidence.json" || parts[4] == "aws-review.json" || parts[4] == "cd-receipt.json" {
			typ = "application/json"
		}
		if parts[4] == "validation.oci.tar" || parts[4] == "service.oci.tar" {
			typ = "application/x-tar"
		}
		w.Header().Set("Content-Type", typ)
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-v%d-%s"`, parts[1], version, parts[4]))
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		w.Header().Set("X-Minka-SHA256", domain.Hash(data))
		w.Write(data)
	default:
		reject(w, sql.ErrNoRows)
	}
}

func (wb *web) stream(w http.ResponseWriter, r *http.Request, s session, from string) {
	select {
	case wb.streams <- struct{}{}:
		defer func() { <-wb.streams }()
	default:
		reject(w, domain.ErrBusy)
		return
	}
	cursor, err := strconv.ParseInt(from, 10, 64)
	if err != nil || cursor < 0 {
		reject(w, domain.ErrInvalid)
		return
	}
	if last := r.Header.Get("Last-Event-ID"); last != "" {
		n, err := strconv.ParseInt(last, 10, 64)
		if err != nil || n < cursor {
			reject(w, domain.ErrInvalid)
			return
		}
		cursor = n
	}
	rc := http.NewResponseController(w)
	pulse := time.NewTicker(12 * time.Second)
	defer pulse.Stop()
	expiry := time.NewTimer(time.Until(time.UnixMilli(s.Expires)))
	defer expiry.Stop()
	started, paused := false, false
	for {
		wb.e.mu.Lock()
		next := wb.e.notified
		closing := wb.e.closing
		blocked := wb.e.queueBlocked
		n, err := cursorOf(wb.e.j.db)
		wb.e.mu.Unlock()
		if closing || err != nil || cursor > n {
			if !started {
				reject(w, domain.ErrStale)
			}
			return
		}
		select {
		case <-s.done:
			return
		default:
		}
		if !started {
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("X-Accel-Buffering", "no")
			started = true
		}
		rc.SetWriteDeadline(time.Now().Add(5 * time.Second))
		// An integrity stop may persist no new journal event. Refresh once
		// without inventing a sequence number or advancing the cursor.
		if n > cursor || blocked && !paused {
			paused = blocked
			_, err = fmt.Fprintf(w, "id: %d\nevent: checkpoint\ndata: %d\n\n", n, n)
			cursor = n
		} else {
			_, err = fmt.Fprint(w, ": connected\n\n")
		}
		if err != nil || rc.Flush() != nil {
			return
		}
		rc.SetWriteDeadline(time.Time{})
		select {
		case <-r.Context().Done():
			return
		case <-s.done:
			return
		case <-expiry.C:
			return
		case <-pulse.C:
		case <-next:
		}
	}
}
