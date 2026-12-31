package console

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/loginprovider"
)

func (a *installation) providerReturn(co *http.Cookie, query string, browser bool) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", testOrigin+api+"/auth/google/callback?"+query, nil)
	r.AddCookie(co)
	if browser {
		r.Header.Set("Accept", "text/html")
	}
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	return w
}

func TestProviderDenialConsumesOnlyBoundFlow(t *testing.T) {
	a := setup(t)
	u, pw := linkClient(a, "owner", true)
	anon := client{installation: a}
	start := func() *http.Cookie {
		return anon.request("POST", api+"/auth/google/start", object{}, "").Result().Cookies()[0]
	}
	co := start()
	deny := "error=access_denied&error_description=private-hint&state="
	if resp := a.providerReturn(co, deny+"other", false); resp.Code != 401 || len(resp.Result().Cookies()) != 0 {
		t.Fatal("unrelated response cleared flow")
	}
	for _, c := range []*http.Cookie{co, u.beginLink(pw)} {
		resp := a.providerReturn(c, deny+"test-state", false)
		cookies := resp.Result().Cookies()
		if resp.Code != 401 || strings.Contains(resp.Body.String(), "private-hint") || len(cookies) != 1 || cookies[0].Name != challenge || cookies[0].MaxAge >= 0 {
			t.Fatal("refusal retained or disclosed")
		}
		if a.linkReturn(c, "").Code != 401 || a.mock.calls != 0 {
			t.Fatal("replayed after denial")
		}
	}
	if u.linkStatus()["pending"] != nil {
		t.Fatal("cancelled link pending")
	}
	var count int
	if e := a.s.db.QueryRow("SELECT COUNT(*) FROM identity_links").Scan(&count); e != nil || count != 0 {
		t.Fatal("retained link verifier")
	}
	a.ui = &frontendBundle{}
	co = start()
	resp := a.providerReturn(co, "code=authorized&state=test-state&iss=https%3A%2F%2Fother.invalid", true)
	if resp.Code != 303 || resp.Header().Get("Location") != "/#identity-retry" || strings.Contains(resp.Body.String(), "authorized") || a.mock.calls != 0 {
		t.Fatal("exchanged or disclosed an untrusted response")
	}
	if a.linkReturn(co, "").Code != 401 || a.mock.calls != 0 {
		t.Fatal("mismatched issuer replayed")
	}
}

func TestOperatorRevocationFencesOutstandingSignIn(t *testing.T) {
	a := setup(t)
	u, pw := linkClient(a, "owner", true)
	peer := a.person("peer", false)
	now := a.s.now()
	a.s.now = func() time.Time { return now }
	id := loginprovider.Identity{Issuer: "https://accounts.google.com", Subject: "123456"}
	if err := a.s.Link(t.Context(), u.name, id); err != nil {
		t.Fatal(err)
	}
	begin := func() *http.Cookie {
		return (client{installation: a}).request("POST", api+"/auth/google/start", object{}, "").Result().Cookies()[0]
	}
	cookie := begin()
	var fence int64
	if err := a.s.db.QueryRow("SELECT MAX(sequence) FROM audit").Scan(&fence); err != nil {
		t.Fatal(err)
	}
	if err := a.s.Revoke(t.Context(), u.name); err != nil {
		t.Fatal(err)
	}
	if _, err := a.s.commitSession(t.Context(), u.id, "", nil, &fence); err == nil {
		t.Fatal("password verification raced revocation")
	}
	if _, err := a.s.commitSession(t.Context(), peer.id, "", nil, &fence); err != nil {
		t.Fatal("another actor lost access")
	}
	if err := a.s.Close(); err != nil {
		t.Fatal(err)
	}
	a.open()
	a.s.now = func() time.Time { return now }
	u.call(401, api+"/session", nil)
	now = now.Add(time.Second)
	if a.providerReturn(cookie, "code=authorized&state=test-state", false).Code != 401 {
		t.Fatal("stale challenge revived session")
	}
	var issued int
	if err := a.s.db.QueryRow("SELECT COUNT(*) FROM audit WHERE action='login_google'").Scan(&issued); err != nil || issued != 0 {
		t.Fatal("revoked callback marked successful")
	}
	if a.providerReturn(begin(), "code=authorized&state=test-state", false).Code != 303 {
		t.Fatal("fresh login blocked")
	}
	(client{installation: a}).call(200, api+"/auth/login", object{"name": u.name, "password": pw})
}

func TestIssuerLinkAndDeadlineBoundAtSessionCommit(t *testing.T) {
	a := setup(t)
	u, _ := linkClient(a, "owner", true)
	id := loginprovider.Identity{Issuer: "https://accounts.google.com", Subject: "123456"}
	if err := a.s.Link(t.Context(), u.name, id); err != nil {
		t.Fatal(err)
	}
	now := a.s.now()
	a.s.now = func() time.Time { return now }
	v := &verifiedLogin{"google", id, now.Unix()}
	if _, err := a.s.issueSession(t.Context(), "", "", v); err == nil {
		t.Fatal("session after expired exchange")
	}
	v.expires++
	if _, err := a.s.issueSession(t.Context(), u.id, "", v); err == nil {
		t.Fatal("operator-selected subject")
	}
	// A rolled-back session must not leave a successful identity audit record.
	if _, err := a.s.db.Exec("CREATE TRIGGER abort_issue BEFORE INSERT ON sessions BEGIN SELECT RAISE(ABORT,'test'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.s.issueSession(t.Context(), "", "", v); err == nil {
		t.Fatal("session issued after failed commit")
	}
	if _, err := a.s.db.Exec("DROP TRIGGER abort_issue"); err != nil {
		t.Fatal(err)
	}
	sess, err := a.s.issueSession(t.Context(), "", "", v)
	if err != nil || sess.User.ID != u.id {
		t.Fatal("identity binding")
	}
	var n int
	if e := a.s.db.QueryRow("SELECT COUNT(*) FROM audit WHERE action='login_google' AND scope='identity' AND actor=? AND subject=?", u.id, domain.Key(id)).Scan(&n); e != nil || n != 1 {
		t.Fatal("audit commitment", n, e)
	}
}
