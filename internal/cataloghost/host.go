// Package cataloghost is the trusted, reviewable boundary for CAT-18.
// The generated business function receives one typed request and a store
// scoped to that request. It never receives the HTTP or provider session.
package cataloghost

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/obahamondev/Minka/internal/catalogkit"
)

type Item = catalogkit.Item
type Request struct {
	Action, ID, Name, Description string
	File                          []byte
}
type Result struct {
	Item  Item
	Items []Item
	File  []byte
}
type Store interface {
	List() ([]Item, error)
	Get(string) (Item, error)
	Create(string, string) (Item, error)
	Update(string, string, string) (Item, error)
	Upload(string, []byte) error
	Download(string) ([]byte, error)
}
type Logic func(Request, Store) (Result, error)

type dataSession interface {
	List(context.Context) ([]Item, error)
	Get(context.Context, string) (Item, error)
	Create(context.Context, string, string) (Item, error)
	Update(context.Context, string, string, string) (Item, error)
	Upload(context.Context, string, []byte) error
	Download(context.Context, string) ([]byte, error)
}

// Record exactly what the authenticated store returned. No business rule
// may turn an unconfirmed provider response into a successful write.
type boundStore struct {
	ctx      context.Context
	session  dataSession
	req      Request
	calls    int
	observed Result
	failure  error
}

func (s *boundStore) allow(method, id, name, desc string, file []byte) bool {
	s.calls++
	r := s.req
	if s.calls != 1 || r.Action != method || r.ID != id || r.Name != name || r.Description != desc || !bytes.Equal(file, r.File) {
		s.failure = catalogkit.ErrDenied
		return false
	}
	return true
}
func (s *boundStore) List() ([]Item, error) {
	if !s.allow("list", "", "", "", nil) {
		return nil, s.failure
	}
	v, e := s.session.List(s.ctx)
	s.observed.Items = slices.Clone(v)
	s.failure = e
	return v, e
}
func (s *boundStore) Get(id string) (Item, error) {
	if !s.allow("get", id, "", "", nil) {
		return Item{}, s.failure
	}
	s.observed.Item, s.failure = s.session.Get(s.ctx, id)
	return s.observed.Item, s.failure
}
func (s *boundStore) Create(name, desc string) (Item, error) {
	if !s.allow("create", "", name, desc, nil) {
		return Item{}, s.failure
	}
	s.observed.Item, s.failure = s.session.Create(s.ctx, name, desc)
	return s.observed.Item, s.failure
}
func (s *boundStore) Update(id, name, desc string) (Item, error) {
	if !s.allow("update", id, name, desc, nil) {
		return Item{}, s.failure
	}
	s.observed.Item, s.failure = s.session.Update(s.ctx, id, name, desc)
	return s.observed.Item, s.failure
}
func (s *boundStore) Upload(id string, b []byte) error {
	if !s.allow("upload", id, "", "", b) {
		return s.failure
	}
	s.failure = s.session.Upload(s.ctx, id, b)
	return s.failure
}
func (s *boundStore) Download(id string) ([]byte, error) {
	if !s.allow("download", id, "", "", nil) {
		return nil, s.failure
	}
	v, e := s.session.Download(s.ctx, id)
	s.observed.File = bytes.Clone(v)
	s.failure = e
	return v, e
}
func (s *boundStore) invoke(fn Logic) (Result, error) {
	in := s.req
	in.File = bytes.Clone(s.req.File)
	got, e := fn(in, s)
	if s.failure != nil {
		return Result{}, s.failure
	}
	if e != nil {
		return Result{}, e
	}
	if s.calls != 1 || got.Item != s.observed.Item || !slices.Equal(got.Items, s.observed.Items) || !bytes.Equal(got.File, s.observed.File) {
		return Result{}, catalogkit.ErrDenied
	}
	return s.observed, nil
}

const sessionCookie = "__Host-minka-catalog"
const projectDigest = "3e3cfcf2ea658a01c5a692b07331a451a4fc6d7bf0e00952458191bc3e718956"
const maxFile = 65536

var itemID = regexp.MustCompile("^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$")

type server struct {
	logic        Logic
	assets       fs.FS
	login        func(context.Context, string, string) (string, error)
	authenticate func(context.Context, string) (dataSession, error)
	mu           sync.Mutex
	window       time.Time
	count        int
}

// New only reads the runtime's allowlisted configuration. Readiness reports
// local configuration, not database health or successful authorization.
func New(logic Logic, public fs.FS) http.Handler {
	s := &server{logic: logic, assets: public}
	sum := sha256.Sum256([]byte(strings.TrimSuffix(os.Getenv("SUPABASE_URL"), "/")))
	if client, e := catalogkit.FromEnv(); e == nil && hex.EncodeToString(sum[:]) == projectDigest {
		s.login = client.Login
		s.authenticate = func(ctx context.Context, token string) (dataSession, error) { return client.Authenticate(ctx, token) }
	}
	return s
}

func jsonReply(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
func problem(w http.ResponseWriter, code int, reason string) {
	jsonReply(w, code, map[string]string{"error": reason})
}
func reject(w http.ResponseWriter, e error) {
	switch {
	case errors.Is(e, catalogkit.ErrUnauthorized):
		problem(w, 401, "authentication_required")
	case errors.Is(e, catalogkit.ErrDenied):
		problem(w, 403, "forbidden")
	case errors.Is(e, catalogkit.ErrInvalid):
		problem(w, 400, "invalid_request")
	case errors.Is(e, catalogkit.ErrNotFound):
		problem(w, 404, "not_found")
	case errors.Is(e, catalogkit.ErrConflict):
		problem(w, 409, "already_exists")
	default:
		problem(w, 503, "service_unavailable")
	}
}

// Cookies never authorize cross-site writes. Non-browser clients use a
// bearer header, with no ambient cookie, and may omit Origin.
func sameOrigin(r *http.Request) bool {
	origin := r.Header.Values("Origin")
	return len(origin) == 1 && origin[0] == "https://"+r.Host &&
		(r.Header.Get("Sec-Fetch-Site") == "" || r.Header.Get("Sec-Fetch-Site") == "same-origin")
}
func bearer(r *http.Request) (string, error) {
	cookies, headers := r.CookiesNamed(sessionCookie), r.Header.Values("Authorization")
	if len(headers) == 1 && len(cookies) == 0 && strings.HasPrefix(headers[0], "Bearer ") {
		value := strings.TrimPrefix(headers[0], "Bearer ")
		if value != "" && len(value) <= 8192 && !strings.ContainsAny(value, " \t,") {
			return value, nil
		}
	}
	if len(cookies) == 1 && len(headers) == 0 && cookies[0].Value != "" {
		if r.Method != "GET" && !sameOrigin(r) {
			return "", catalogkit.ErrDenied
		}
		return cookies[0].Value, nil
	}
	return "", catalogkit.ErrUnauthorized
}
func setSession(w http.ResponseWriter, token string) {
	age := 900
	if token == "" {
		age = -1
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: token, MaxAge: age, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
}
func (s *server) permitLogin() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if time.Since(s.window) >= time.Minute {
		s.window = time.Now()
		s.count = 0
	}
	s.count++
	return s.count <= 10
}
func (s *server) session(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		problem(w, 405, "method_not_allowed")
		return
	}
	if !sameOrigin(r) {
		reject(w, catalogkit.ErrDenied)
		return
	}
	if r.URL.Path == "/api/logout" {
		setSession(w, "")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if !s.permitLogin() {
		problem(w, 429, "rate_limited")
		return
	}
	typ, _, e := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if e != nil || typ != "application/x-www-form-urlencoded" {
		reject(w, catalogkit.ErrInvalid)
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8192))
	defer clear(raw)
	values, parseErr := url.ParseQuery(string(raw))
	if err != nil || parseErr != nil || len(values) != 2 || len(values["email"]) != 1 || len(values["password"]) != 1 {
		reject(w, catalogkit.ErrInvalid)
		return
	}
	if s.login == nil || s.authenticate == nil {
		reject(w, catalogkit.ErrUnavailable)
		return
	}
	token, e := s.login(r.Context(), values.Get("email"), values.Get("password"))
	if e == nil && len(token) > 0 && len(token) <= 3800 {
		_, e = s.authenticate(r.Context(), token)
	} else if e == nil {
		e = catalogkit.ErrUnauthorized
	}
	if e != nil {
		if errors.Is(e, catalogkit.ErrUnavailable) {
			reject(w, e)
			return
		}
		reject(w, catalogkit.ErrUnauthorized)
		return
	}
	setSession(w, token)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func validateText(text string, max int) bool {
	return text != "" && len(text) <= max*4 && utf8.ValidString(text) && utf8.RuneCountInString(text) <= max &&
		strings.TrimSpace(text) == text && !strings.ContainsAny(text, "<>") && strings.IndexFunc(text, func(c rune) bool {
		return unicode.IsControl(c) || unicode.In(c, unicode.Cf, unicode.Zl, unicode.Zp)
	}) < 0
}

func fields(r *http.Request, in *Request) error {
	typ, _, e := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if e != nil || typ != "application/json" {
		return catalogkit.ErrInvalid
	}
	buf, e := io.ReadAll(io.LimitReader(r.Body, 8193))
	if e != nil || len(buf) > 8192 || !utf8.Valid(buf) {
		return catalogkit.ErrInvalid
	}
	dec := json.NewDecoder(bytes.NewReader(buf))
	first, e := dec.Token()
	if e != nil || first != json.Delim('{') {
		return catalogkit.ErrInvalid
	}
	names := map[string]string{}
	for dec.More() {
		key, e := dec.Token()
		if e != nil || key != "name" && key != "description" {
			return catalogkit.ErrInvalid
		}
		k := key.(string)
		var v string
		if _, ok := names[k]; ok || dec.Decode(&v) != nil {
			return catalogkit.ErrInvalid
		}
		names[k] = v
	}
	end, e := dec.Token()
	if e != nil || end != json.Delim('}') || dec.Decode(new(any)) != io.EOF || !validateText(names["name"], 100) || !validateText(names["description"], 1000) {
		return catalogkit.ErrInvalid
	}
	in.Name, in.Description = names["name"], names["description"]
	return nil
}

func fileBody(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxFile+4096)
	typ, _, e := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if e != nil || typ != "multipart/form-data" {
		return nil, catalogkit.ErrInvalid
	}
	mr, e := r.MultipartReader()
	if e != nil {
		return nil, catalogkit.ErrInvalid
	}
	part, e := mr.NextRawPart()
	if e != nil || part.FormName() != "file" || part.FileName() == "" || len(part.Header.Values("Content-Type")) != 1 || part.Header.Get("Content-Transfer-Encoding") != "" {
		return nil, catalogkit.ErrInvalid
	}
	media, _, e := mime.ParseMediaType(part.Header.Get("Content-Type"))
	if e != nil || media != "text/plain" {
		return nil, catalogkit.ErrInvalid
	}
	b, e := io.ReadAll(io.LimitReader(part, maxFile+1))
	if e != nil || len(b) < 1 || len(b) > maxFile || !utf8.Valid(b) || bytes.IndexFunc(b, func(c rune) bool {
		return unicode.IsControl(c) && c != '\t' && c != '\n' && c != '\r'
	}) >= 0 {
		return nil, catalogkit.ErrInvalid
	}
	if _, e = mr.NextRawPart(); e != io.EOF {
		return nil, catalogkit.ErrInvalid
	}
	return b, nil
}

func action(w http.ResponseWriter, r *http.Request) (Request, error) {
	var in Request
	rest := strings.TrimPrefix(r.URL.Path, "/api/catalog")
	switch {
	case rest == "":
		switch r.Method {
		case "GET":
			in.Action = "list"
		case "POST":
			in.Action = "create"
		}
	case strings.HasPrefix(rest, "/"):
		parts := strings.Split(rest[1:], "/")
		if !itemID.MatchString(parts[0]) || parts[0] == "00000000-0000-0000-0000-000000000000" {
			return in, catalogkit.ErrInvalid
		}
		in.ID = parts[0]
		switch {
		case len(parts) == 1 && r.Method == "GET":
			in.Action = "get"
		case len(parts) == 1 && r.Method == "PATCH":
			in.Action = "update"
		case len(parts) == 2 && parts[1] == "file":
			if r.Method == "GET" {
				in.Action = "download"
			}
			if r.Method == "POST" {
				in.Action = "upload"
			}
		case len(parts) > 1:
			return in, catalogkit.ErrNotFound
		}
	default:
		return in, catalogkit.ErrNotFound
	}
	var e error
	switch in.Action {
	case "":
		e = catalogkit.ErrInvalid
	case "create", "update":
		e = fields(r, &in)
	case "upload":
		in.File, e = fileBody(w, r)
	default:
		if r.ContentLength != 0 {
			e = catalogkit.ErrInvalid
		}
	}
	return in, e
}

func (s *server) catalog(w http.ResponseWriter, r *http.Request) {
	token, e := bearer(r)
	if e != nil {
		reject(w, e)
		return
	}
	if s.authenticate == nil || s.logic == nil {
		reject(w, catalogkit.ErrUnavailable)
		return
	}
	in, e := action(w, r)
	if e != nil {
		reject(w, e)
		return
	}
	sess, e := s.authenticate(r.Context(), token)
	if e != nil {
		reject(w, e)
		return
	}
	store := boundStore{ctx: r.Context(), session: sess, req: in}
	out, e := store.invoke(s.logic)
	if e != nil {
		reject(w, e)
		return
	}
	switch in.Action {
	case "download":
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="catalog.txt"`)
		_, _ = w.Write(out.File)
	case "upload":
		jsonReply(w, 201, map[string]string{"status": "stored"})
	case "list":
		if out.Items == nil {
			out.Items = []Item{}
		}
		jsonReply(w, 200, map[string]any{"items": out.Items})
	case "create":
		jsonReply(w, 201, out.Item)
	default:
		jsonReply(w, 200, out.Item)
	}
}

// Static authentication markup is maintained outside the generated bundle.
// There is no JavaScript, model-supplied stylesheet or signup form here.
const loginHTML = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Sign in · Private catalog</title><link rel="stylesheet" href="/signin.css"></head>
<body><main><p>MINKA · CAT-18</p><h1>Private catalog</h1>
<form method="post" action="/api/session" autocomplete="off">
<label>Test account<input type="email" name="email" required maxlength="254"></label>
<label>Password<input type="password" name="password" required maxlength="4096"></label>
<button>Sign in</button></form><small>Dedicated test accounts only. Sessions expire after 15 minutes.</small></main></body></html>`
const loginCSS = `*{box-sizing:border-box}body{background:#101525;color:#e2ebf2;display:grid;place-items:center;min-height:100svh;font:16px/1.5 system-ui;margin:0}main{padding:2rem;max-width:26rem;width:100%}p{color:#5ee7cf;font-size:.8rem;letter-spacing:.18em}h1{font-weight:550;letter-spacing:-.04em}label,input,button{display:block;width:100%}input,button{padding:.8rem;border-radius:.5rem;font:inherit;border:1px solid #76809c;background:#1e2637;color:white;margin:.25rem 0 1rem}button{background:#5ee7cf;color:#121827;font-weight:650;cursor:pointer}small{color:#b3c3cc}`

func (s *server) asset(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" && r.Method != "HEAD" {
		problem(w, 405, "method_not_allowed")
		return
	}
	mimeType := "text/html; charset=utf-8"
	var b []byte
	switch r.URL.Path {
	case "/login":
		b = []byte(loginHTML)
	case "/signin.css":
		mimeType = "text/css; charset=utf-8"
		b = []byte(loginCSS)
	case "/", "/app.js", "/theme.css":
		name := "index.html"
		if r.URL.Path == "/app.js" {
			name, mimeType = "app.js", "text/javascript; charset=utf-8"
		}
		if r.URL.Path == "/theme.css" {
			name, mimeType = "theme.css", "text/css; charset=utf-8"
		}
		raw, e := fs.ReadFile(s.assets, name)
		if e != nil {
			reject(w, catalogkit.ErrUnavailable)
			return
		}
		b = raw
	default:
		reject(w, catalogkit.ErrNotFound)
		return
	}
	w.Header().Set("Content-Type", mimeType)
	if r.Method != "HEAD" {
		_, _ = w.Write(b)
	}
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "private, no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; connect-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'; object-src 'none'")
	if r.URL.RawQuery != "" || r.URL.RawPath != "" || r.URL.ForceQuery || r.Header.Get("Content-Encoding") != "" || len(r.Header.Values("Content-Type")) > 1 {
		reject(w, catalogkit.ErrInvalid)
		return
	}
	if len(r.Header.Values("Origin")) > 0 && !sameOrigin(r) {
		reject(w, catalogkit.ErrDenied)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	r = r.WithContext(ctx)
	switch {
	case r.URL.Path == "/ready":
		if r.Method != "GET" {
			problem(w, 405, "method_not_allowed")
			return
		}
		if s.authenticate == nil || s.logic == nil || s.assets == nil {
			reject(w, catalogkit.ErrUnavailable)
			return
		}
		jsonReply(w, 200, map[string]string{"status": "ready"})
	case r.URL.Path == "/api/session" || r.URL.Path == "/api/logout":
		s.session(w, r)
	case r.URL.Path == "/api/catalog" || strings.HasPrefix(r.URL.Path, "/api/catalog/"):
		s.catalog(w, r)
	default:
		s.asset(w, r)
	}
}
