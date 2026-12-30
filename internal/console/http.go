// The HTTP boundary owns authentication and scope. Controllers receive no
// cookies, provider tokens, raw headers or unrestricted filesystem paths.
package console

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/obahamondev/Minka"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/loginprovider"
	"github.com/obahamondev/Minka/internal/store"
	"github.com/obahamondev/Minka/internal/telemetry"
	"github.com/obahamondev/Minka/internal/workflow"
)

const (
	api       = "/api/v1"
	ws        = api + "/workspaces/{workspace}"
	project   = ws + "/projects/{project}"
	ticket    = project + "/tickets/{ticket}"
	sid       = "__Host-minka"
	challenge = "__Host-minka-flow"
)

type Providers interface {
	Names() []string
	Begin(string) (loginprovider.Flow, error)
	Finish(context.Context, string, string, string, string) (loginprovider.Identity, error)
}

type Server struct {
	s            *Store
	origin, host string
	bindings     *TrackerBindings
	stageCache   store.StageCache
	providers    Providers
	graph        workflow.Workflow
	ui           *frontendBundle
	mux          *http.ServeMux
	logins       chan struct{}
	streams      chan struct{}
	wakes        map[chan struct{}]streamScope
	mu           sync.Mutex
	windows      map[string]window
}

type window struct {
	count int
	until int64
}
type object = map[string]any
type request struct {
	c             *Server
	r             *http.Request
	tx            *sql.Tx
	who           session
	w, p, t, role string
	now           int64
	after         func(context.Context) error
	input         []byte
	changed       bool
	auditBinding  string
	readCheck     *readCheck
}
type handler func(*request) (any, error)

var errScope = errors.New("unknown scope")
var errMethod = errors.New("method unavailable")
var errLimit = errors.New("rate limit")
var errCursor = errors.New("stale cursor")

func New(s *Store, origin string, providers Providers) (*Server, error) {
	return NewWithBindings(s, origin, providers, nil)
}

func NewWithBindings(s *Store, origin string, providers Providers, bindings *TrackerBindings) (*Server, error) {
	u, e := url.Parse(origin)
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || origin != "https://"+u.Host || s == nil || providers == nil {
		return nil, domain.ErrInvalid
	}
	if r := bindings.readerSession(); r != s.reader || r != nil && !r.allowsOrigin(origin, providers) {
		return nil, domain.ErrDenied
	}
	g, e := workflow.Parse(minka.PreviewWorkflow())
	if e != nil {
		return nil, e
	}
	// No fixture auto-approval, production or model grant can cross this boundary.
	if g.Mode != "preview" {
		return nil, domain.ErrDenied
	}
	if err := g.Validate(); err != nil {
		return nil, err
	}
	c := &Server{s: s, bindings: bindings, origin: origin, host: u.Host, providers: providers, graph: g, mux: http.NewServeMux(), logins: make(chan struct{}, 2), streams: make(chan struct{}, 64), windows: make(map[string]window)}
	c.mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { respond(w, 200, object{"status": "ok"}) })
	c.mux.HandleFunc("GET /readyz", c.ready)
	c.ui = loadFrontend()
	c.mux.HandleFunc("GET /{$}", c.consoleIndex)
	c.mux.HandleFunc("GET /_minka/{asset...}", c.consoleAsset)
	c.mux.HandleFunc("GET "+api+"/capabilities", c.capabilities)
	c.mux.HandleFunc("GET /favicon.svg", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/svg+xml")
		_, _ = io.WriteString(w, minka.Favicon())
	})
	c.mux.HandleFunc("POST "+api+"/auth/link/{provider}/start", c.linkStart)
	c.mux.HandleFunc("GET "+api+"/auth/links", c.links)
	c.mux.HandleFunc("POST "+api+"/auth/link/{provider}/confirm", c.linkConfirm)
	c.mux.HandleFunc("POST "+api+"/auth/login", c.login)
	c.mux.HandleFunc("POST "+api+"/auth/{provider}/start", c.start)
	c.mux.HandleFunc("GET "+api+"/auth/{provider}/callback", c.callback)
	c.mux.HandleFunc("GET "+api+"/auth/complete", func(w http.ResponseWriter, r *http.Request) {
		if c.ui != nil && strings.Contains(r.Header.Get("Accept"), "text/html") {
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		respond(w, 200, object{"next": api + "/session"})
	})
	c.mux.HandleFunc("POST "+api+"/auth/renew", c.rotate)
	c.mux.HandleFunc("POST "+api+"/auth/logout", c.rotate)
	c.route("GET "+api+"/session", "", func(q *request) (any, error) { return q.who, nil })
	c.routes()
	return c, nil
}

func (c *Server) ready(w http.ResponseWriter, r *http.Request) {
	var users int
	if err := c.s.db.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM users").Scan(&users); err != nil || users < 1 {
		respond(w, 503, object{"control_plane": false, "worker": false})
		return
	}
	respond(w, 200, object{"control_plane": true, "worker": false, "ui": c.ui != nil, "execution": "intake_only"})
}
func (c *Server) capabilities(w http.ResponseWriter, r *http.Request) {
	respond(w, 200, object{"api": api, "authentication": append([]string{"password"}, c.providers.Names()...), "ui": c.ui != nil, "worker": false, "tracker_writes": c.bindings.allowsIssueRequests(), "private_reader": c.bindings.readerSession() != nil, "workflow": c.graph.ID, "workflow_digest": c.graph.Hash(), "production": false})
}

// Require the exact TLS origin. No forwarded header or wildcard Host is trusted.
func (c *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; base-uri 'none'")
	w.Header().Set("X-Request-ID", rand.Text())
	if session := c.bindings.readerSession(); session != nil && !session.allows(r.Method, r.URL.Path) {
		fail(w, domain.ErrDenied)
		return
	}
	if r.TLS == nil || r.Host != c.host || r.URL.RawPath != "" || len(r.Header.Values("Origin")) > 1 {
		fail(w, domain.ErrDenied)
		return
	}
	if v := r.Header.Get("Origin"); (v != "" || r.Method == "POST") && v != c.origin {
		fail(w, domain.ErrDenied)
		return
	}
	if r.Method == "POST" {
		med, _, e := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if e != nil || med != "application/json" || r.URL.RawQuery != "" {
			fail(w, domain.ErrInvalid)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 65536)
	}
	c.mux.ServeHTTP(w, r)
}

func respond(w http.ResponseWriter, status int, out any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(out)
}
func fail(w http.ResponseWriter, e error) {
	status, code := 500, "internal_error"
	switch {
	case errors.Is(e, errUnauthenticated):
		status, code = 401, "authentication_required"
	case errors.Is(e, domain.ErrDenied):
		status, code = 403, "forbidden"
	case errors.Is(e, errScope), errors.Is(e, sql.ErrNoRows):
		status, code = 404, "not_found"
	case errors.Is(e, domain.ErrInvalid):
		status, code = 400, "invalid_request"
	case errors.Is(e, domain.ErrStale), errors.Is(e, domain.ErrConflict):
		status, code = 409, "review_current_version"
	case errors.Is(e, errCursor):
		status, code = 410, "reload_snapshot"
	case errors.Is(e, domain.ErrWait):
		status, code = 422, "setup_required"
	case errors.Is(e, errLimit):
		status, code = 429, "rate_limit"
		w.Header().Set("Retry-After", "60")
	case errors.Is(e, errMethod):
		status, code = 503, "unavailable"
	}
	respond(w, status, object{"code": code, "message": http.StatusText(status), "request_id": w.Header().Get("X-Request-ID")})
}

func decode(r *http.Request, dst any) error {
	b, err := io.ReadAll(r.Body)
	if err != nil || domain.Strict(b, dst) != nil {
		return domain.ErrInvalid
	}
	return nil
}
func (q *request) decode(v any) error {
	if domain.Strict(q.input, v) != nil {
		return domain.ErrInvalid
	}
	return nil
}
func authenticate(tx *sql.Tx, r *http.Request, now int64) (session, error) {
	cookies := r.CookiesNamed(sid)
	if len(cookies) != 1 {
		return session{}, errUnauthenticated
	}
	sess, e := lookup(tx, cookies[0].Value, now)
	if e != nil {
		return session{}, e
	}
	if r.Method == "POST" && (len(r.Header.Values("X-CSRF-Token")) != 1 || subtle.ConstantTimeCompare([]byte(r.Header.Get("X-CSRF-Token")), []byte(sess.CSRF)) != 1) {
		return session{}, domain.ErrDenied
	}
	return sess, nil
}
func (c *Server) route(pattern, requires string, h handler) {
	c.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		q := &request{r: r, c: c, w: r.PathValue("workspace"), p: r.PathValue("project"), t: r.PathValue("ticket")}
		if r.Method == "POST" {
			b, e := io.ReadAll(r.Body)
			if e != nil || len(b) == 0 || domain.Sensitive(b) {
				fail(w, domain.ErrInvalid)
				return
			}
			q.input = b
		}
		var response any
		e := c.s.write(r.Context(), func(tx *sql.Tx) error {
			q.tx = tx
			q.now = c.s.now().Unix()
			var e error
			if q.who, e = authenticate(tx, r, q.now); e != nil {
				return e
			}
			if limit := c.bindings.readerSession(); limit != nil && q.who.User.ID != limit.grant.Actor {
				return domain.ErrDenied
			}
			if e = q.authorize(requires); e != nil {
				return e
			}
			if r.Method == "POST" {
				// Imported portable observations cannot be promoted to a local workflow.
				if observedTicket(q.t) {
					return domain.ErrDenied
				}
				if !c.allow("command:"+q.who.User.ID, 120) {
					return errLimit
				}
				response, e = q.once(h)
			} else {
				response, e = h(q)
			}
			return e
		})
		if e != nil {
			if c := q.readCheck; c != nil && c.duplicate && errors.Is(e, domain.ErrConflict) {
				telemetry.Bind(r.Context(), c.ref("duplicate"))
				w.Header().Set(checkHeader, "duplicate")
			}
			fail(w, e)
			return
		}
		if q.readCheck != nil {
			// A checked replay is an authenticated read of an immutable result.
			// Do not reconcile the queue, start I/O or wake listeners here.
			telemetry.Bind(r.Context(), q.readCheck.ref("replay"))
			w.Header().Set(checkHeader, "replay")
			respond(w, http.StatusOK, response)
			return
		}
		if q.after != nil {
			if err := q.after(r.Context()); err != nil {
				q.auditBinding = ""
				w.Header().Set("X-Minka-Reconciliation", "pending")
			}
		}
		if pattern == "POST "+project+"/tracker/imports" || pattern == "POST "+project+"/tickets/confirm" || pattern == "POST "+project+"/inbox/{id}/decision" || pattern == "POST "+ticket+"/sync" || pattern == "POST "+ticket+"/publish" {
			// The admission intent has committed. A retry must replay it, never
			// pretend it failed or dispatch a second issue when reconciliation stalls.
			if _, err := c.finishAdmissions(q.w, q.p); err != nil {
				w.Header().Set("X-Minka-Reconciliation", "pending")
			}
		}
		// Hints are sent only after the transaction commits. Membership
		// replacement wakes this workspace so revoked readers reauthorize.
		if pattern == "POST "+ws+"/members" {
			c.wakeProject(q.w, "")
		} else if r.Method == "POST" && q.p != "" && (q.changed || q.after != nil) {
			c.wakeProject(q.w, q.p)
		}
		if q.auditBinding != "" {
			telemetry.Bind(r.Context(), q.auditBinding)
		}
		respond(w, 200, response)
	})
}

// Reauthorization precedes replay. A cached result can never reinstate a role.
func (q *request) once(h handler) (any, error) {
	k := q.r.Header.Get("Idempotency-Key")
	if len(q.r.Header.Values("Idempotency-Key")) != 1 || len(k) < 8 || !domain.ID(k) || domain.Sensitive([]byte(k)) {
		return nil, domain.ErrInvalid
	}
	uid := q.who.User.ID
	scope := domain.Key(q.r.Pattern, q.r.URL.Path)
	digest := domain.Hash(q.input)
	if len(q.r.Header.Values(checkHeader)) != 0 {
		if err := q.requirePriorImport(scope, digest); err != nil {
			return nil, err
		}
	}
	var fingerprint string
	var prev json.RawMessage
	e := q.tx.QueryRow("SELECT fingerprint,result FROM commands WHERE user_id=? AND scope=? AND request_key=?", uid, scope, k).Scan(&fingerprint, &prev)
	if e == nil {
		if fingerprint != digest {
			return nil, domain.ErrConflict
		}
		if q.readCheck != nil && string(prev) != q.readCheck.committed {
			return nil, domain.ErrCorrupt
		}
		return prev, nil
	}
	if !errors.Is(e, sql.ErrNoRows) {
		return nil, e
	}
	out, e := h(q)
	if e != nil {
		return nil, e
	}
	if q.readCheck != nil {
		// A negative check must never be capable of a new admission.
		return nil, domain.ErrDenied
	}
	data, e := json.Marshal(out)
	if e != nil {
		return nil, e
	}
	if _, e = q.tx.Exec("INSERT INTO commands VALUES(?,?,?,?,?,?)", uid, scope, k, digest, []byte(data), q.now); e != nil {
		return nil, e
	}
	return out, audit(q.tx, uid, q.r.Pattern, scope, digest, q.now)
}

func (c *Server) allow(key string, max int) bool {
	now := c.s.now().Unix()
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.windows) >= 4096 {
		for k, v := range c.windows {
			if v.until <= now {
				delete(c.windows, k)
			}
		}
		if _, known := c.windows[key]; !known && len(c.windows) >= 4096 {
			return false
		}
	}
	v := c.windows[key]
	if v.until <= now {
		v = window{until: now + 60}
	}
	if v.count >= max {
		return false
	}
	v.count++
	c.windows[key] = v
	return true
}
func (c *Server) authAllowed(r *http.Request) bool {
	host, _, e := net.SplitHostPort(r.RemoteAddr)
	return e == nil && host != "" && c.allow("login:"+strings.ToLower(host), 15)
}
