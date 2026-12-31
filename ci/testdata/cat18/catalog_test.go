// Included only by the independent, networkless CAT-18 QA job.
// No provider login, database, browser or real project is involved.
package main

import (
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

const catItemID = "11111111-1111-4111-8111-111111111111"

func catHandler(t *testing.T) http.Handler {
	t.Helper()
	t.Setenv("SUPABASE_URL", "https://yzrifpghghdkvsszairu.supabase.co")
	t.Setenv("SUPABASE_PUBLISHABLE_KEY", "sb_publishable_"+strings.Repeat("x", 32))
	return routes()
}

func catRequest(t *testing.T, h http.Handler, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	var body, media string
	if method == "PATCH" || method == "POST" {
		body = `{"name":"Catalog","description":"A local example"}`
		media = "application/json"
		if strings.HasSuffix(path, "/file") {
			media = "multipart/form-data; boundary=cat18"
			body = "--cat18\r\nContent-Disposition: form-data; name=\"file\"; filename=\"note.txt\"\r\nContent-Type: text/plain\r\n\r\nexample\r\n--cat18--\r\n"
		}
	}
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if media != "" {
		r.Header.Set("Content-Type", media)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	raw := w.Body.String()
	if strings.Contains(raw, ".supabase.co") || strings.Contains(raw, "sb_publishable_") || strings.Contains(raw, "sb_secret_") {
		t.Fatal("configuration leak")
	}
	return w
}

func TestCAT18Ready(t *testing.T) {
	w := catRequest(t, catHandler(t), "GET", "/ready")
	media, _, e := mime.ParseMediaType(w.Header().Get("Content-Type"))
	var v map[string]string
	if w.Code != 200 || e != nil || media != "application/json" || json.Unmarshal(w.Body.Bytes(), &v) != nil || v["status"] != "ready" {
		t.Fatal("configured application readiness")
	}
}

func TestCAT18Home(t *testing.T) {
	w := catRequest(t, catHandler(t), "GET", "/")
	media, _, e := mime.ParseMediaType(w.Header().Get("Content-Type"))
	if w.Code != 200 || e != nil || media != "text/html" || !strings.Contains(strings.ToLower(w.Body.String()), "catalog") {
		t.Fatal("catalog index")
	}
}

func TestCAT18Unauthorized(t *testing.T) {
	h := catHandler(t)
	const api = "/api/catalog"
	const item = api + "/" + catItemID
	for _, route := range [][2]string{{"GET", api}, {"POST", api}, {"GET", item}, {"PATCH", item}, {"GET", item + "/file"}, {"POST", item + "/file"}} {
		if catRequest(t, h, route[0], route[1]).Code != http.StatusUnauthorized {
			t.Fatal("anonymous request accepted or wrong status")
		}
	}
}

// A recording store checks the generated dispatcher without any provider.
type catStore struct {
	calls []Request
	err   error
}

func catItem() Item                        { return Item{ID: catItemID, Name: "Café", Description: "An item"} }
func (d *catStore) record(r Request) error { d.calls = append(d.calls, r); return d.err }
func (d *catStore) List() ([]Item, error) {
	return []Item{catItem()}, d.record(Request{Action: "list"})
}
func (d *catStore) Get(id string) (Item, error) {
	return catItem(), d.record(Request{Action: "get", ID: id})
}
func (d *catStore) Create(name, description string) (Item, error) {
	return catItem(), d.record(Request{Action: "create", Name: name, Description: description})
}
func (d *catStore) Update(id, name, description string) (Item, error) {
	return catItem(), d.record(Request{Action: "update", ID: id, Name: name, Description: description})
}
func (d *catStore) Upload(id string, b []byte) error {
	return d.record(Request{Action: "upload", ID: id, File: append([]byte(nil), b...)})
}
func (d *catStore) Download(id string) ([]byte, error) {
	return []byte("retrieved"), d.record(Request{Action: "download", ID: id})
}
func catDispatch(t *testing.T, failure error) {
	t.Helper()
	for _, tc := range []struct {
		in  Request
		out Result
	}{
		{Request{Action: "list"}, Result{Items: []Item{catItem()}}},
		{Request{Action: "get", ID: catItemID}, Result{Item: catItem()}},
		{Request{Action: "create", Name: "One", Description: "New"}, Result{Item: catItem()}},
		{Request{Action: "update", ID: catItemID, Name: "Two", Description: "Edited"}, Result{Item: catItem()}},
		{Request{Action: "upload", ID: catItemID, File: []byte("submitted")}, Result{}},
		{Request{Action: "download", ID: catItemID}, Result{File: []byte("retrieved")}},
	} {
		db := &catStore{err: failure}
		in := tc.in
		in.File = append([]byte(nil), tc.in.File...)
		got, e := catalog(in, db)
		if len(db.calls) != 1 || !reflect.DeepEqual(db.calls[0], tc.in) {
			t.Fatal("incorrect store call")
		}
		if !errors.Is(e, failure) || failure == nil && !reflect.DeepEqual(got, tc.out) {
			t.Fatal("incorrect result or error")
		}
	}
}
func TestCAT18Dispatch(t *testing.T) { catDispatch(t, nil) }
func TestCAT18Errors(t *testing.T)   { catDispatch(t, errors.New("synthetic store failure")) }
func TestCAT18Unknown(t *testing.T) {
	db := &catStore{}
	_, e := catalog(Request{Action: "unknown", ID: catItemID}, db)
	if !errors.Is(e, ErrInvalid) || len(db.calls) != 0 {
		t.Fatal("unrecognized operation")
	}
}
