package console

import (
	"crypto/rand"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/loginprovider"
)

const linkStartURL = api + "/auth/link/google/start"
const linkConfirmURL = api + "/auth/link/google/confirm"
const linksURL = api + "/auth/links"

func linkClient(a *installation, name string, first bool) (client, string) {
	a.t.Helper()
	password := rand.Text()
	user, err := a.s.CreateUser(a.t.Context(), name, []byte(password), first)
	if err != nil {
		a.t.Fatal(err)
	}
	s, err := a.s.issue(a.t.Context(), user.ID, "")
	if err != nil {
		a.t.Fatal(err)
	}
	return client{installation: a, token: s.token, csrf: s.CSRF, id: user.ID, name: user.Name}, password
}
func (u client) beginLink(password string) *http.Cookie {
	u.t.Helper()
	r := u.request("POST", linkStartURL, object{"password": password}, "")
	if r.Code != 200 || strings.Contains(r.Body.String(), password) || len(r.Result().Cookies()) != 1 {
		u.t.Fatal("reauthentication", r.Code)
	}
	co := r.Result().Cookies()[0]
	if co.Name != challenge || !co.HttpOnly || !co.Secure || co.SameSite != http.SameSiteLaxMode || co.Path != "/" {
		u.t.Fatal("link cookie")
	}
	return co
}
func (a *installation) linkReturn(co *http.Cookie, extra string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", testOrigin+api+"/auth/google/callback?code=authorized&state=test-state"+extra, nil)
	r.AddCookie(co) // Strict session is withheld during the provider redirect.
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	return w
}
func (u client) linkStatus() object {
	u.t.Helper()
	return u.call(200, linksURL, nil)["providers"].([]any)[0].(object)
}

func TestLinkRequiresSameSessionAndConfirmation(t *testing.T) {
	a := setup(t)
	u, password := linkClient(a, "owner", true)
	stale := u
	stale.csrf = "wrong"
	stale.call(403, linkStartURL, object{"password": password})
	u.call(401, linkStartURL, object{"password": rand.Text()})
	u.call(503, api+"/auth/link/github/start", object{"password": password})
	if u.linkStatus()["linked"] != false {
		t.Fatal("implicit link")
	}
	co := u.beginLink(password)
	if a.linkReturn(co, "&code=other").Code != 401 || a.linkReturn(co, "&error=&error=denied").Code != 401 || a.mock.calls != 0 {
		t.Fatal("ambiguous callback")
	}
	back := a.linkReturn(co, "")
	if back.Code != 303 || back.Header().Get("Location") != api+"/auth/complete" || a.mock.calls != 1 {
		t.Fatal("link callback", back.Code)
	}
	for _, c := range back.Result().Cookies() {
		if c.Name == sid {
			t.Fatal("link callback issued a session")
		}
	}
	if a.linkReturn(co, "").Code != 401 || a.mock.calls != 1 {
		t.Fatal("code replay")
	}
	view := u.linkStatus()
	if view["linked"] != false || view["pending"] == nil {
		t.Fatal("linked without confirmation")
	}
	input := object{"confirmation_id": view["pending"].(object)["confirmation_id"]}
	if strings.Contains(u.request("GET", linksURL, nil, "").Body.String(), "123456") {
		t.Fatal("full subject exposed")
	}
	second, e := a.s.issue(t.Context(), u.id, "")
	if e != nil {
		t.Fatal(e)
	}
	other := u
	other.token, other.csrf = second.token, second.CSRF
	if other.linkStatus()["pending"] != nil {
		t.Fatal("transferred link")
	}
	other.call(409, linkConfirmURL, input)
	stale.call(403, linkConfirmURL, input)
	u.call(409, api+"/auth/link/github/confirm", input)
	if u.call(200, linkConfirmURL, input)["linked"] != true {
		t.Fatal("link failed")
	}
	u.call(409, linkConfirmURL, input)
	if v := u.linkStatus(); v["linked"] != true || v["pending"] != nil {
		t.Fatal("link not persisted")
	}
	var count int
	if e = a.s.db.QueryRow("SELECT (SELECT count(*) FROM commands)+(SELECT count(*) FROM connections)+(SELECT count(*) FROM identity_links)").Scan(&count); e != nil || count != 0 {
		t.Fatal("link must not create tracker permissions or command records", e)
	}
	anon := client{installation: a}
	start := anon.request("POST", api+"/auth/google/start", object{}, "")
	login := a.linkReturn(start.Result().Cookies()[0], "")
	if login.Code != 303 {
		t.Fatal("provider login after confirmation", login.Code)
	}
	for _, c := range login.Result().Cookies() {
		if c.Name == sid {
			anon.token = c.Value
		}
	}
	if anon.call(200, api+"/session", nil)["user"].(object)["id"] != u.id {
		t.Fatal("login resolved another user")
	}
}

func TestLinkCollisionExpiryAndRevocation(t *testing.T) {
	a := setup(t)
	first := a.person("first", true)
	if e := a.s.Link(t.Context(), first.name, loginprovider.Identity{Issuer: "https://accounts.google.com", Subject: "123456"}); e != nil {
		t.Fatal(e)
	}
	u, password := linkClient(a, "second", false)
	co := u.beginLink(password)
	if a.linkReturn(co, "").Code != 303 {
		t.Fatal("link rejected before explicit confirmation")
	}
	confirm := object{"confirmation_id": u.linkStatus()["pending"].(object)["confirmation_id"]}
	u.call(409, linkConfirmURL, confirm)
	if u.linkStatus()["pending"] != nil || u.linkStatus()["linked"] != false || first.linkStatus()["linked"] != true {
		t.Fatal("identity reassigned")
	}

	co = u.beginLink(password)
	if a.linkReturn(co, "").Code != 303 {
		t.Fatal("callback")
	}
	confirm["confirmation_id"] = u.linkStatus()["pending"].(object)["confirmation_id"]
	now := a.s.now().Add(301 * time.Second)
	a.s.now = func() time.Time { return now }
	u.call(409, linkConfirmURL, confirm)
	co = u.beginLink(password)
	if e := a.s.Revoke(t.Context(), u.name); e != nil {
		t.Fatal(e)
	}
	calls := a.mock.calls
	if a.linkReturn(co, "").Code != 401 || a.mock.calls != calls {
		t.Fatal("exchange after revocation")
	}
	u.call(401, linksURL, nil)
}

func TestLinkUpgradePreservesV3Identities(t *testing.T) {
	root := filepath.Join(t.TempDir(), "v3")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "console.sqlite")
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(schema + connectionSchema + trackerSchema + portableSchema + `
 PRAGMA application_id=0x4d4b4350; PRAGMA user_version=3;
 INSERT INTO users(id,name,created) VALUES('existing','existing',1);
 INSERT INTO identities VALUES('https://accounts.google.com','123456','existing');`); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	a := &installation{t: t, root: root, mock: &mockProvider{}}
	a.open()
	defer a.s.Close()
	var version int
	if err = a.s.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version < 4 {
		t.Fatal("upgrade", err, version)
	}
	anon := client{installation: a}
	start := anon.request("POST", api+"/auth/google/start", object{}, "")
	back := a.linkReturn(start.Result().Cookies()[0], "")
	if back.Code != 303 {
		t.Fatal("migrated login", back.Code)
	}
	for _, co := range back.Result().Cookies() {
		if co.Name == sid {
			anon.token = co.Value
		}
	}
	if anon.call(200, api+"/session", nil)["user"].(object)["id"] != "existing" || anon.linkStatus()["linked"] != true {
		t.Fatal("legacy identity lost")
	}
}
