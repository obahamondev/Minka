package cataloghost

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/obahamondev/Minka/internal/catalogkit"
)

// These tests exercise the fixed HTTP boundary only. No source from a
// candidate or provider is invoked here.
type sessionStub struct {
	dataSession
	calls   int
	payload []byte
}

const id = "af360e19-81e5-4f9e-9409-01b3a11451c1"

func (s *sessionStub) Create(_ context.Context, n, d string) (Item, error) {
	s.calls++
	return Item{ID: id, Name: n, Description: d}, nil
}
func (s *sessionStub) Upload(_ context.Context, _ string, b []byte) error {
	s.calls++
	s.payload = bytes.Clone(b)
	return nil
}
func (s *sessionStub) Download(_ context.Context, _ string) ([]byte, error) {
	s.calls++
	return bytes.Clone(s.payload), nil
}
func hostStub(logic Logic) (*server, *sessionStub) {
	data := &sessionStub{}
	return &server{assets: fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("local test")}}, logic: logic,
		login: func(_ context.Context, email, password string) (string, error) {
			if email == "test@example.invalid" && password == "synthetic" {
				return "test-session", nil
			}
			return "", catalogkit.ErrUnauthorized
		},
		authenticate: func(_ context.Context, bearer string) (dataSession, error) {
			if bearer != "test-session" {
				return nil, catalogkit.ErrUnauthorized
			}
			return data, nil
		}}, data
}
func call(s http.Handler, method, path, typ string, body io.Reader, origin string, cookie *http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "https://catalog.invalid"+path, body)
	if typ != "" {
		req.Header.Set("Content-Type", typ)
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	return w
}

func TestCatalogHTTPBoundary(t *testing.T) {
	create := func(r Request, db Store) (Result, error) {
		item, e := db.Create(r.Name, r.Description)
		return Result{Item: item}, e
	}
	srv, session := hostStub(create)
	const same = "https://catalog.invalid"
	post := func(path string, body string, origin string, cookie *http.Cookie) *httptest.ResponseRecorder {
		typ := "application/json"
		if path == "/api/session" {
			typ = "application/x-www-form-urlencoded"
		}
		return call(srv, "POST", path, typ, strings.NewReader(body), origin, cookie)
	}
	valid := `{"name":"Peru","description":"Andes"}`
	login := "email=test%40example.invalid&password=synthetic"
	for _, foreign := range []string{"", "https://other.invalid"} {
		if w := post("/api/session", login, foreign, nil); w.Code != 403 {
			t.Fatal("cross site login", w.Code)
		}
	}
	auth := post("/api/session", login, same, nil)
	cookies := auth.Result().Cookies()
	if auth.Code != 303 || len(cookies) != 1 || !cookies[0].HttpOnly || !cookies[0].Secure || cookies[0].SameSite != http.SameSiteStrictMode || cookies[0].MaxAge != 900 || strings.Contains(auth.Body.String(), "test-session") {
		t.Fatal("private session")
	}
	token := cookies[0]
	for _, invalid := range []string{`{}`, `{"name":"a","name":"b","description":"c"}`, `{"Name":"a","description":"b"}`, `{"name":"a","description":"b","owner_id":"x"}`, valid + "{}", `{"name":" a","description":"b"}`, strings.Repeat("x", 8200)} {
		if w := post("/api/catalog", invalid, same, token); w.Code != 400 || session.calls != 0 {
			t.Fatal("accepted invalid body", w.Code)
		}
	}
	if w := post("/api/catalog", valid, "", nil); w.Code != 401 {
		t.Fatal("unauthenticated")
	}
	if w := post("/api/catalog", valid, "", token); w.Code != 403 {
		t.Fatal("missing origin")
	}
	if w := post("/api/catalog", valid, "https://other.invalid", token); w.Code != 403 {
		t.Fatal("foreign origin")
	}
	if w := post("/api/catalog", valid, same, token); w.Code != 201 || session.calls != 1 || !strings.Contains(w.Body.String(), id) {
		t.Fatal("create", w.Code)
	}
	if w := post("/api/logout", "", same, token); w.Code != 204 || w.Result().Cookies()[0].MaxAge != -1 {
		t.Fatal("logout")
	}
	if w := call(srv, "GET", "/login", "", nil, "", nil); w.Code != 200 || !strings.Contains(w.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") || strings.Contains(w.Body.String(), "<script") {
		t.Fatal("unsafe login")
	}
	if w := call(srv, "GET", "/supabase/migrations/file.sql", "", nil, "", nil); w.Code != 404 {
		t.Fatal("unlisted asset")
	}
}

func TestCatalogOneScopedOperation(t *testing.T) {
	in := Request{Action: "create", Name: "A", Description: "B"}
	for _, fn := range []Logic{
		func(r Request, s Store) (Result, error) { return Result{}, nil },
		func(r Request, s Store) (Result, error) { _, _ = s.Create("X", "Y"); return Result{}, nil },
		func(r Request, s Store) (Result, error) {
			_, _ = s.Create("A", "B")
			_, _ = s.Create("A", "B")
			return Result{}, nil
		},
		func(r Request, s Store) (Result, error) {
			_, _ = s.Create("A", "B")
			return Result{Item: Item{ID: "unconfirmed"}}, nil
		},
	} {
		ses := &sessionStub{}
		scoped := boundStore{ctx: t.Context(), session: ses, req: in}
		if _, e := scoped.invoke(fn); !errors.Is(e, catalogkit.ErrDenied) || ses.calls > 1 {
			t.Fatal("unconfirmed, substituted or repeated operation")
		}
	}
}

func TestCatalogTextAttachment(t *testing.T) {
	const path = "/api/catalog/" + id + "/file"
	srv, ses := hostStub(func(r Request, s Store) (Result, error) {
		if r.Action == "upload" {
			return Result{}, s.Upload(r.ID, r.File)
		}
		b, e := s.Download(r.ID)
		return Result{File: b}, e
	})
	for _, tt := range []struct {
		count  int
		b      []byte
		status int
	}{{2, []byte("ok"), 400}, {1, []byte{0}, 400}, {1, bytes.Repeat([]byte("x"), 65537), 400}, {1, []byte("Prueba de archivo\n"), 201}} {
		var buf bytes.Buffer
		parts := multipart.NewWriter(&buf)
		for range tt.count {
			p, e := parts.CreatePart(textproto.MIMEHeader{"Content-Type": {"text/plain"}, "Content-Disposition": {`form-data; name="file"; filename="smoke.txt"`}})
			if e != nil {
				t.Fatal(e)
			}
			if _, e = p.Write(tt.b); e != nil {
				t.Fatal(e)
			}
		}
		if e := parts.Close(); e != nil {
			t.Fatal(e)
		}
		request := httptest.NewRequest("POST", "https://catalog.invalid"+path, &buf)
		request.Header.Set("Content-Type", parts.FormDataContentType())
		request.Header.Set("Authorization", "Bearer test-session")
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, request)
		if w.Code != tt.status {
			t.Fatal("file validation", w.Code)
		}
	}
	if ses.calls != 1 {
		t.Fatal("invalid object stored")
	}
	file := call(srv, "GET", path, "", nil, "", &http.Cookie{Name: sessionCookie, Value: "test-session"})
	if file.Code != 200 || file.Body.String() != "Prueba de archivo\n" || !strings.HasPrefix(file.Header().Get("Content-Disposition"), "attachment;") {
		t.Fatal("download")
	}
}
