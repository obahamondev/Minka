// Package catalogkit is the bounded Supabase adapter for CAT-18. The caller
// must keep both the service configuration and signed-in session server-side.
package catalogkit

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/mail"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	ErrInvalid      = errors.New("invalid catalog input")
	ErrUnauthorized = errors.New("authenticated session required")
	ErrDenied       = errors.New("catalog access denied")
	ErrNotFound     = errors.New("catalog resource not found")
	ErrConflict     = errors.New("catalog resource already exists")
	ErrUnavailable  = errors.New("catalog service unavailable")
)

const (
	requestTimeout = 10 * time.Second
	fileLimit      = 65536
	listLimit      = 100
	table          = "/rest/v1/catalog_items"
	storage        = "/storage/v1/object/"
	columns        = "id,name,description,owner_id"
)

var (
	originPattern    = regexp.MustCompile(`^https://[a-z0-9]{20}\.supabase\.co/?$`)
	publicKeyPattern = regexp.MustCompile(`^sb_publishable_[a-zA-Z0-9_-]{20,128}$`)
	tokenPattern     = regexp.MustCompile(`^[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+$`)
	uuidPattern      = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
)

type Client struct {
	origin, key string
	http        *http.Client
}

type Session struct {
	client       *Client
	owner, token string
	expires      int64
}

type Item struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

func (Client) String() string    { return "catalogkit.Client" }
func (Client) GoString() string  { return "catalogkit.Client" }
func (Session) String() string   { return "catalogkit.Session" }
func (Session) GoString() string { return "catalogkit.Session" }

// FromEnv accepts only the operator's canonical hosted project URL and a
// publishable key. Legacy anon JWTs, secret keys and custom origins fail closed.
func FromEnv() (*Client, error) {
	return newClient(os.Getenv("SUPABASE_URL"), os.Getenv("SUPABASE_PUBLISHABLE_KEY"))
}

func newClient(origin, key string) (*Client, error) {
	if !originPattern.MatchString(origin) || !publicKeyPattern.MatchString(key) {
		return nil, ErrInvalid
	}
	transport := &http.Transport{
		Proxy: nil, DisableCompression: true, MaxResponseHeaderBytes: 16 << 10,
		TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 8 * time.Second,
		MaxConnsPerHost: 8, MaxIdleConnsPerHost: 4, IdleConnTimeout: 30 * time.Second,
	}
	return &Client{origin: strings.TrimSuffix(origin, "/"), key: key, http: &http.Client{
		Transport: transport, Timeout: requestTimeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func uuid(s string) bool {
	return uuidPattern.MatchString(s) && s != "00000000-0000-0000-0000-000000000000"
}
func text(s string, max int) bool {
	return len(s) > 0 && len(s) <= max*utf8.UTFMax && utf8.ValidString(s) && utf8.RuneCountInString(s) <= max &&
		strings.TrimSpace(s) == s && !strings.ContainsAny(s, "<>") &&
		strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) }) < 0
}
func fileText(b []byte) bool {
	if len(b) < 1 || len(b) > fileLimit || !utf8.Valid(b) {
		return false
	}
	return bytes.IndexFunc(b, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' && r != '\r' }) < 0
}

// Never return upstream text, request headers, transport errors or URLs.
func failure(status int, b []byte, auth bool) error {
	switch status {
	case 401:
		return ErrUnauthorized
	case 403:
		return ErrDenied
	case 404:
		return ErrNotFound
	case 409:
		return ErrConflict
	case 400, 413, 422:
		if auth {
			return ErrUnauthorized
		}
		var v struct{ Code, Error string }
		_ = json.Unmarshal(b, &v)
		for _, code := range []string{v.Code, v.Error} {
			switch code {
			case "Duplicate", "ResourceAlreadyExists", "KeyAlreadyExists", "23505":
				return ErrConflict
			case "NoSuchKey", "not_found":
				return ErrNotFound
			case "AccessDenied", "42501":
				return ErrDenied
			}
		}
		return ErrInvalid
	default:
		return ErrUnavailable
	}
}

func (c *Client) call(ctx context.Context, method, path, token string, body []byte, limit int) ([]byte, error) {
	if c == nil || c.http == nil || ctx == nil || ctx.Err() != nil {
		return nil, ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	r, e := http.NewRequestWithContext(ctx, method, c.origin+path, bytes.NewReader(body))
	if e != nil {
		return nil, ErrInvalid
	}
	r.Header.Set("apikey", c.key)
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	download := strings.HasPrefix(path, storage) && method == http.MethodGet
	r.Header.Set("Accept", "application/json")
	if download {
		r.Header.Set("Accept", "text/plain")
	}
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
		switch {
		case strings.HasPrefix(path, table):
			r.Header.Set("Prefer", "return=representation")
		case strings.HasPrefix(path, storage):
			r.Header.Set("Content-Type", "text/plain")
			r.Header.Set("x-upsert", "false")
		}
	}
	resp, e := c.http.Do(r)
	if e != nil {
		return nil, ErrUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && !(method == http.MethodPost && resp.StatusCode == http.StatusCreated) {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
		return nil, failure(resp.StatusCode, detail, strings.HasPrefix(path, "/auth/"))
	}
	media, p, e := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if e != nil || (download && media != "text/plain") || (!download && media != "application/json" && media != "application/vnd.pgrst.object+json") ||
		(p["charset"] != "" && !strings.EqualFold(p["charset"], "utf-8")) || resp.ContentLength > int64(limit) {
		return nil, ErrUnavailable
	}
	b, e := io.ReadAll(io.LimitReader(resp.Body, int64(limit)+1))
	if e != nil || len(b) > limit || !utf8.Valid(b) {
		return nil, ErrUnavailable
	}
	return b, nil
}

type user struct {
	ID, Aud, Role string
	Anonymous     *bool `json:"is_anonymous"`
}

func (u user) matches(owner string) bool {
	return u.ID == owner && u.Aud == "authenticated" && u.Role == "authenticated" && u.Anonymous != nil && !*u.Anonymous
}

// Unverified claims are used only to reject an unsuitable token. A positive
// identity requires the project's Auth service to validate this exact bearer.
func (c *Client) claims(token string) (string, int64, error) {
	if c == nil || c.http == nil || len(token) > 8192 || !tokenPattern.MatchString(token) {
		return "", 0, ErrUnauthorized
	}
	raw, e := base64.RawURLEncoding.DecodeString(strings.Split(token, ".")[1])
	var v struct {
		Iss, Sub, Aud, Role string
		Session             string `json:"session_id"`
		Anonymous           *bool  `json:"is_anonymous"`
		Exp                 int64
	}
	if e != nil || json.Unmarshal(raw, &v) != nil || v.Iss != c.origin+"/auth/v1" || !uuid(v.Sub) || !uuid(v.Session) ||
		v.Exp <= time.Now().Unix() {
		return "", 0, ErrUnauthorized
	}
	if v.Role != "authenticated" || v.Aud != "authenticated" || v.Anonymous == nil || *v.Anonymous {
		return "", 0, ErrDenied
	}
	return v.Sub, v.Exp, nil
}

// Authenticate accepts the access token alone, without a Bearer prefix.
// Do not persist the resulting session or reuse it across user requests.
func (c *Client) Authenticate(ctx context.Context, bearer string) (*Session, error) {
	owner, expires, e := c.claims(bearer)
	if e != nil {
		return nil, e
	}
	data, e := c.call(ctx, http.MethodGet, "/auth/v1/user", bearer, nil, 64<<10)
	if e != nil {
		return nil, e
	}
	var u user
	if json.Unmarshal(data, &u) != nil {
		return nil, ErrUnavailable
	}
	if !u.matches(owner) {
		return nil, ErrDenied
	}
	if expires <= time.Now().Unix() {
		return nil, ErrUnauthorized
	}
	return &Session{client: c, owner: owner, token: bearer, expires: expires}, nil
}

// Login exchanges a dedicated test user's credentials for one access token.
// Neither the password nor a refresh token is stored. Call Authenticate before use.
func (c *Client) Login(ctx context.Context, email, password string) (string, error) {
	if len(email) > 254 || len(password) == 0 || len(password) > 4096 || !utf8.ValidString(password) {
		return "", ErrInvalid
	}
	addr, e := mail.ParseAddress(email)
	if e != nil || addr.Name != "" || addr.Address != email {
		return "", ErrInvalid
	}
	body, _ := json.Marshal(map[string]string{"email": email, "password": password})
	data, e := c.call(ctx, http.MethodPost, "/auth/v1/token?grant_type=password", "", body, 64<<10)
	if e != nil {
		return "", e
	}
	defer clear(data)
	var result struct {
		Token string `json:"access_token"`
		Type  string `json:"token_type"`
		User  user
	}
	if json.Unmarshal(data, &result) != nil || !strings.EqualFold(result.Type, "bearer") {
		return "", ErrUnauthorized
	}
	owner, _, e := c.claims(result.Token)
	if e != nil {
		return "", e
	}
	if !result.User.matches(owner) {
		return "", ErrDenied
	}
	return result.Token, nil
}

type row struct {
	Item
	Owner string `json:"owner_id"`
}

func (s *Session) active() bool {
	return s != nil && s.client != nil && s.expires > time.Now().Unix() && uuid(s.owner) && s.token != ""
}

func (s *Session) items(ctx context.Context, method, id, name, description string) ([]Item, error) {
	if !s.active() {
		return nil, ErrUnauthorized
	}
	if (method == http.MethodPatch || id != "") && !uuid(id) {
		return nil, ErrInvalid
	}
	query := url.Values{"select": {columns}}
	if method != http.MethodPost {
		query.Set("owner_id", "eq."+s.owner)
	}
	if id != "" {
		query.Set("id", "eq."+id)
	}
	var body []byte
	many := method == http.MethodGet && id == ""
	if many {
		query.Set("order", "created_at.desc,id.asc")
		query.Set("limit", "100")
	} else if method != http.MethodGet {
		if !text(name, 100) || !text(description, 1000) {
			return nil, ErrInvalid
		}
		body, _ = json.Marshal(map[string]string{"name": name, "description": description})
	}
	data, e := s.client.call(ctx, method, table+"?"+query.Encode(), s.token, body, 1<<20)
	if e != nil {
		return nil, e
	}
	var rows []row
	if json.Unmarshal(data, &rows) != nil || rows == nil || len(rows) > listLimit {
		return nil, ErrUnavailable
	}
	if !many && len(rows) == 0 {
		if method == http.MethodPost {
			return nil, ErrUnavailable
		}
		return nil, ErrNotFound
	}
	if !many && len(rows) != 1 {
		return nil, ErrUnavailable
	}
	out := make([]Item, 0, len(rows))
	for _, v := range rows {
		if v.Owner != s.owner || id != "" && v.ID != id {
			return nil, ErrDenied
		}
		if !uuid(v.ID) || !text(v.Name, 100) || !text(v.Description, 1000) {
			return nil, ErrUnavailable
		}
		out = append(out, v.Item)
	}
	return out, nil
}

// List returns at most the 100 newest owned items.
func (s *Session) List(ctx context.Context) ([]Item, error) {
	return s.items(ctx, http.MethodGet, "", "", "")
}
func (s *Session) one(ctx context.Context, method, id, name, description string) (Item, error) {
	rows, e := s.items(ctx, method, id, name, description)
	if e != nil {
		return Item{}, e
	}
	return rows[0], nil
}
func (s *Session) Get(ctx context.Context, id string) (Item, error) {
	if !uuid(id) {
		return Item{}, ErrInvalid
	}
	return s.one(ctx, http.MethodGet, id, "", "")
}
func (s *Session) Create(ctx context.Context, name, description string) (Item, error) {
	return s.one(ctx, http.MethodPost, "", name, description)
}
func (s *Session) Update(ctx context.Context, id, name, description string) (Item, error) {
	return s.one(ctx, http.MethodPatch, id, name, description)
}

func (s *Session) file(ctx context.Context, id string, data []byte, write bool) ([]byte, error) {
	if write && !fileText(data) {
		return nil, ErrInvalid
	}
	if _, e := s.Get(ctx, id); e != nil {
		return nil, e
	}
	if !s.active() {
		return nil, ErrUnauthorized
	}
	path := "catalog-files/" + s.owner + "/" + id + "/file.txt"
	if !write {
		b, e := s.client.call(ctx, http.MethodGet, storage+"authenticated/"+path, s.token, nil, fileLimit)
		if e != nil {
			return nil, e
		}
		if !fileText(b) {
			return nil, ErrUnavailable
		}
		return b, nil
	}
	raw, e := s.client.call(ctx, http.MethodPost, storage+path, s.token, data, 8192)
	if e != nil {
		return nil, e
	}
	var saved struct{ Key string }
	if json.Unmarshal(raw, &saved) != nil || saved.Key != path {
		return nil, ErrUnavailable
	}
	return nil, nil
}

func (s *Session) Upload(ctx context.Context, id string, data []byte) error {
	_, e := s.file(ctx, id, data, true)
	return e
}

func (s *Session) Download(ctx context.Context, id string) ([]byte, error) {
	return s.file(ctx, id, nil, false)
}
