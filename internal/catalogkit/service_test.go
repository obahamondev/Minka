package catalogkit

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

const (
	origin   = "https://abcdefghijklmnopqrst.supabase.co"
	owner    = "11111111-1111-4111-8111-111111111111"
	itemID   = "22222222-2222-4222-8222-222222222222"
	other    = "33333333-3333-4333-8333-333333333333"
	filePath = "catalog-files/" + owner + "/" + itemID + "/file.txt"
)

type fakeTransport func(*http.Request) (*http.Response, error)

func (fn fakeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }
func response(status int, data string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json; charset=UTF-8"}}, Body: io.NopCloser(strings.NewReader(data)), ContentLength: -1}
}

func client(t *testing.T, rt fakeTransport) *Client {
	t.Helper()
	c, e := newClient(origin+"/", "sb_publishable_"+strings.Repeat("x", 32))
	if e != nil || c.http.Transport.(*http.Transport).Proxy != nil || c.http.Timeout == 0 {
		t.Fatal("unsafe transport")
	}
	c.http.Transport = rt
	return c
}

type object map[string]any

func encode(v any) string { b, _ := json.Marshal(v); return string(b) }
func testToken(changes object) string {
	v := object{"sub": owner, "session_id": other, "aud": "authenticated", "role": "authenticated", "iss": origin + "/auth/v1", "exp": time.Now().Add(time.Hour).Unix(), "is_anonymous": false}
	for k, x := range changes {
		v[k] = x
	}
	// An opaque header and signature are accepted only by this synthetic transport.
	return "test." + base64.RawURLEncoding.EncodeToString([]byte(encode(v))) + ".test"
}
func userData(id string, anon bool) object {
	return object{"id": id, "role": "authenticated", "aud": "authenticated", "is_anonymous": anon}
}
func itemRow(id string) string {
	return encode([]object{{"id": itemID, "owner_id": id, "name": "Café", "description": "Útil"}})
}

func TestScopeAndSession(t *testing.T) {
	key := "sb_publishable_" + strings.Repeat("x", 32)
	for _, u := range []string{strings.Replace(origin, "https", "http", 1), origin + ".invalid", origin + "/rest/v1", origin + "?query", origin + ":443", "https://someone@" + origin[8:], "https://localhost"} {
		if _, e := newClient(u, key); e != ErrInvalid {
			t.Fatal("untrusted URL")
		}
	}
	for _, k := range []string{"", "sb_secret_" + strings.Repeat("x", 32), testToken(object{"role": "anon"}), key + "\n"} {
		if _, e := newClient(origin, k); e != ErrInvalid {
			t.Fatal("invalid key")
		}
	}
	calls := 0
	c := client(t, func(r *http.Request) (*http.Response, error) {
		calls++
		return response(200, encode(userData(owner, false))), nil
	})
	for _, v := range []string{"", "Bearer " + testToken(nil), key, testToken(object{"role": "service_role"}), testToken(object{"role": "anon"}),
		testToken(object{"is_anonymous": true}), testToken(object{"is_anonymous": nil}), testToken(object{"session_id": ""}),
		testToken(object{"iss": "https://example.invalid/auth/v1"}), testToken(object{"exp": 1})} {
		if s, e := c.Authenticate(t.Context(), v); e == nil || s != nil {
			t.Fatal("bad session")
		}
	}
	if calls != 0 {
		t.Fatal("sent unsuitable bearer")
	}
	for _, v := range []object{userData(other, false), userData(owner, true), {"id": owner, "role": "authenticated", "aud": "authenticated", "user_metadata": object{"is_anonymous": false}}} {
		c.http.Transport = fakeTransport(func(r *http.Request) (*http.Response, error) { return response(200, encode(v)), nil })
		if _, e := c.Authenticate(t.Context(), testToken(nil)); e != ErrDenied {
			t.Fatal("wrong remote user")
		}
	}
}

func TestPasswordAndOwnedOperations(t *testing.T) {
	ctx := t.Context()
	token := testToken(nil)
	calls := []string{}
	var c *Client
	c = client(t, func(r *http.Request) (*http.Response, error) {
		path := r.URL.Path
		calls = append(calls, r.Method+" "+path)
		if end, ok := r.Context().Deadline(); !ok || time.Until(end) > requestTimeout {
			t.Fatal("unbounded API call")
		}
		if r.URL.Scheme+"://"+r.URL.Host != origin || r.Header.Get("apikey") != c.key || strings.Contains(r.URL.String(), token) {
			t.Fatal("bad origin or key")
		}
		b, _ := io.ReadAll(r.Body)
		if path == "/auth/v1/token" {
			var v map[string]string
			if r.Method != "POST" || r.URL.RawQuery != "grant_type=password" || r.Header.Get("Authorization") != "" || json.Unmarshal(b, &v) != nil ||
				len(v) != 2 || v["email"] != "fixture@example.invalid" || v["password"] != "synthetic only" {
				t.Fatal("wrong login request")
			}
			return response(200, encode(object{"access_token": token, "token_type": "bearer", "refresh_token": "ignored", "user": userData(owner, false)})), nil
		}
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Fatal("missing user authorization")
		}
		switch path {
		case "/auth/v1/user":
			if r.Method != "GET" {
				t.Fatal("user lookup")
			}
			return response(200, encode(userData(owner, false))), nil
		case table:
			q := r.URL.Query()
			if q.Get("select") != columns || r.Method != "POST" && q.Get("owner_id") != "eq."+owner {
				t.Fatal("unscoped query")
			}
			if r.Method == "GET" && q.Get("id") == "" {
				if q.Get("limit") != "100" || q.Get("order") == "" {
					t.Fatal("unbounded listing")
				}
			} else if r.Method != "POST" && q.Get("id") != "eq."+itemID {
				t.Fatal("id predicate")
			}
			if r.Method != "GET" {
				var v map[string]string
				if json.Unmarshal(b, &v) != nil || len(v) != 2 || v["name"] != "Café" || v["description"] != "Útil" || r.Header.Get("Prefer") != "return=representation" {
					t.Fatal("caller controlled ownership or unconfirmed write")
				}
				if r.Method == "POST" {
					return response(201, itemRow(owner)), nil
				}
			}
			return response(200, itemRow(owner)), nil
		case storage + filePath:
			if r.Method != "POST" || r.Header.Get("x-upsert") != "false" || r.Header.Get("Content-Type") != "text/plain" || string(b) != "nota\n" {
				t.Fatal("unsafe upload")
			}
			return response(200, encode(object{"Key": filePath})), nil
		case storage + "authenticated/" + filePath:
			if r.Method != "GET" || r.URL.RawQuery != "" {
				t.Fatal("download path")
			}
			resp := response(200, "nota\n")
			resp.Header.Set("Content-Type", "text/plain; charset=utf-8")
			return resp, nil
		}
		t.Fatal("unexpected endpoint")
		return nil, nil
	})
	got, e := c.Login(ctx, "fixture@example.invalid", "synthetic only")
	if e != nil || got != token {
		t.Fatal("login")
	}
	s, e := c.Authenticate(ctx, got)
	if e != nil {
		t.Fatal("authenticate", e)
	}
	if strings.Contains(fmt.Sprintf("%+v %#v", s, c), token) || strings.Contains(fmt.Sprintf("%+v %#v", c, s), c.key) {
		t.Fatal("unsafe diagnostics")
	}
	item := Item{itemID, "Café", "Útil"}
	if x, e := s.Create(ctx, item.Name, item.Description); e != nil || x != item {
		t.Fatal(e)
	}
	if x, e := s.List(ctx); e != nil || len(x) != 1 || x[0] != item {
		t.Fatal(e)
	}
	if x, e := s.Get(ctx, itemID); e != nil || x != item {
		t.Fatal(e)
	}
	if x, e := s.Update(ctx, itemID, item.Name, item.Description); e != nil || x != item {
		t.Fatal(e)
	}
	if e = s.Upload(ctx, itemID, []byte("nota\n")); e != nil {
		t.Fatal(e)
	}
	if x, e := s.Download(ctx, itemID); e != nil || string(x) != "nota\n" {
		t.Fatal(e)
	}
	if len(calls) != 10 || calls[6] != "GET "+table || calls[8] != "GET "+table {
		t.Fatal("missing ownership checks")
	}
	public, _ := json.Marshal(item)
	if bytes.Contains(public, []byte(owner)) || !bytes.Contains(public, []byte(`"id":`)) {
		t.Fatal("public fields")
	}
}

func TestRejectCrossOwnerAndInvalidInput(t *testing.T) {
	ctx := t.Context()
	rows := itemRow(other)
	calls := 0
	c := client(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != table {
			t.Fatal("storage requested without ownership")
		}
		calls++
		return response(200, rows), nil
	})
	s := Session{c, owner, testToken(nil), time.Now().Unix() + 60}
	for _, x := range []string{"", " leading", "trailing ", "<b>html</b>", "a\nb", "\u202e", "\xff", strings.Repeat("界", 101)} {
		if _, e := s.Create(ctx, x, "valid"); e != ErrInvalid {
			t.Fatal("name accepted")
		}
	}
	if !text(strings.Repeat("界", 100), 100) || !text(strings.Repeat("界", 1000), 1000) {
		t.Fatal("unicode limit")
	}
	if _, e := s.Update(ctx, itemID, "item", strings.Repeat("界", 1001)); e != ErrInvalid {
		t.Fatal("description limit")
	}
	if _, e := s.Get(ctx, itemID+"/other"); e != ErrInvalid {
		t.Fatal("unsafe path")
	}
	for _, bad := range [][]byte{nil, {0}, {0xff}, bytes.Repeat([]byte{'a'}, fileLimit+1)} {
		if e := s.Upload(ctx, itemID, bad); e != ErrInvalid {
			t.Fatal("invalid file")
		}
	}
	if calls != 0 || !fileText(bytes.Repeat([]byte{'a'}, fileLimit)) {
		t.Fatal("size fence")
	}
	if _, e := s.List(ctx); e != ErrDenied {
		t.Fatal("foreign row")
	}
	if e := s.Upload(ctx, itemID, []byte("note")); e != ErrDenied {
		t.Fatal("foreign upload")
	}
	if _, e := s.Download(ctx, itemID); e != ErrDenied {
		t.Fatal("foreign download")
	}
	rows = "[]"
	if _, e := s.Update(ctx, itemID, "x", "y"); e != ErrNotFound {
		t.Fatal("empty update")
	}
	if _, e := s.Download(ctx, itemID); e != ErrNotFound {
		t.Fatal("invisible download")
	}
	s.expires = 1
	if _, e := s.List(ctx); e != ErrUnauthorized {
		t.Fatal("expired auth")
	}
}

func TestTransportFailures(t *testing.T) {
	ctx := t.Context()
	calls := 0
	c := client(t, func(r *http.Request) (*http.Response, error) {
		calls++
		resp := response(302, "private")
		resp.Header.Set("Location", "https://outside.invalid")
		return resp, nil
	})
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, e := c.Authenticate(cancelled, testToken(nil)); e != ErrUnavailable || calls != 0 {
		t.Fatal("request after cancellation")
	}
	if _, e := c.Authenticate(ctx, testToken(nil)); e != ErrUnavailable || calls != 1 {
		t.Fatal("redirect followed")
	}
	for code, want := range map[int]error{401: ErrUnauthorized, 403: ErrDenied, 404: ErrNotFound, 409: ErrConflict, 429: ErrUnavailable, 503: ErrUnavailable} {
		c.http.Transport = fakeTransport(func(r *http.Request) (*http.Response, error) { return response(code, "private upstream error"), nil })
		if _, e := c.Authenticate(ctx, testToken(nil)); e != want {
			t.Fatal("unsafe error", code)
		}
	}
	c.http.Transport = fakeTransport(func(r *http.Request) (*http.Response, error) { return nil, errors.New("private upstream URL") })
	if _, e := c.Authenticate(ctx, testToken(nil)); e != ErrUnavailable {
		t.Fatal("leaked transport error")
	}
	c.http.Transport = fakeTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == table {
			return response(200, itemRow(owner)), nil
		}
		if r.Method == "POST" {
			return response(400, `{"error":"Duplicate"}`), nil
		}
		v := response(200, strings.Repeat("x", fileLimit+1))
		v.Header.Set("Content-Type", "text/plain")
		return v, nil
	})
	s := Session{c, owner, testToken(nil), time.Now().Unix() + 60}
	if _, e := s.Download(ctx, itemID); e != ErrUnavailable {
		t.Fatal("overlong stream")
	}
	if e := s.Upload(ctx, itemID, []byte("note")); e != ErrConflict {
		t.Fatal("duplicate upload")
	}
}
