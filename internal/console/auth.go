package console

import (
	"context"
	"crypto/rand"
	"database/sql"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/loginprovider"
	"github.com/obahamondev/Minka/internal/telemetry"
)

// Link is a local operator action. The identity must be checked against the
// provider by the operator. Neither email nor a tracker account is a join key.
func (s *Store) Link(ctx context.Context, name string, identity loginprovider.Identity) error {
	if !loginprovider.ValidIdentity(identity) {
		return domain.ErrInvalid
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		var user string
		if e := tx.QueryRow("SELECT id FROM users WHERE name=?", strings.ToLower(name)).Scan(&user); e != nil {
			return domain.ErrDenied
		}
		if _, e := tx.Exec("INSERT INTO identities VALUES(?,?,?)", identity.Issuer, identity.Subject, user); e != nil {
			return domain.ErrConflict
		}
		return audit(tx, user, "operator_link", "operator", domain.Key(identity), s.now().Unix())
	})
}
func cookie(w http.ResponseWriter, name, value string, end int64, mode http.SameSite) {
	co := &http.Cookie{Name: name, Value: value, Path: "/", Expires: time.Unix(end, 0).UTC(), Secure: true, HttpOnly: true, SameSite: mode}
	if value == "" {
		co.MaxAge = -1
	}
	http.SetCookie(w, co)
}
func (c *Server) completeLogin(w http.ResponseWriter, r *http.Request, uid, prior string) {
	sess, e := c.s.issue(r.Context(), uid, prior)
	sendSession(w, r, sess, e)
}
func sendSession(w http.ResponseWriter, r *http.Request, sess session, e error) {
	if e != nil {
		fail(w, e)
		return
	}
	cookie(w, sid, sess.token, sess.Expires, http.SameSiteStrictMode)
	// The Strict session cookie can be withheld along a cross-site redirect.
	// Land on a clean same-origin URL before asking for the session.
	if r.Method == "GET" {
		http.Redirect(w, r, api+"/auth/complete", http.StatusSeeOther)
		return
	}
	respond(w, 200, sess)
}
func (c *Server) login(w http.ResponseWriter, r *http.Request) {
	if !c.authAllowed(r) {
		fail(w, errLimit)
		return
	}
	var v struct{ Name, Password string }
	if decode(r, &v) != nil || len(v.Name) > 63 || len(v.Password) > 1024 {
		telemetry.Bind(r.Context(), domain.Key("console.login.failure.v1", "invalid_request"))
		fail(w, errUnauthenticated)
		return
	}
	if !c.allow("account:"+domain.Key(strings.ToLower(v.Name)), 8) {
		fail(w, errLimit)
		return
	}
	select {
	case c.logins <- struct{}{}:
		defer func() { <-c.logins }()
	default:
		fail(w, errLimit)
		return
	}
	pass := []byte(v.Password)
	defer clear(pass)
	// Password verification intentionally runs outside the write transaction.
	// Carry a high-water mark across it so a concurrent revocation wins.
	var watermark int64
	if e := c.s.db.QueryRowContext(r.Context(), "SELECT COALESCE(MAX(sequence),0) FROM audit").Scan(&watermark); e != nil {
		telemetry.Bind(r.Context(), domain.Key("console.login.failure.v1", "audit_read"))
		fail(w, errUnauthenticated)
		return
	}
	u, e := c.s.credential(r.Context(), v.Name, pass)
	if e != nil {
		stage := "credential_check"
		if e == errCredentialRead {
			stage = "account_read"
		}
		telemetry.Bind(r.Context(), domain.Key("console.login.failure.v1", stage))
		fail(w, errUnauthenticated)
		return
	}
	if limit := c.bindings.readerSession(); limit != nil && u.ID != limit.grant.Actor {
		fail(w, errUnauthenticated)
		return
	}
	sess, err := c.s.commitSession(r.Context(), u.ID, "", nil, &watermark)
	if err != nil {
		telemetry.Bind(r.Context(), domain.Key("console.login.failure.v1", "session_commit"))
		fail(w, errUnauthenticated)
		return
	}
	sendSession(w, r, sess, nil)
}
func (c *Server) rotate(w http.ResponseWriter, r *http.Request) {
	if decode(r, &struct{}{}) != nil {
		fail(w, domain.ErrInvalid)
		return
	}
	logout := r.URL.Path == api+"/auth/logout"
	var sess session
	e := c.s.write(r.Context(), func(tx *sql.Tx) error {
		now := c.s.now().Unix()
		var e error
		sess, e = authenticate(tx, r, now)
		if limit := c.bindings.readerSession(); e == nil && limit != nil && sess.User.ID != limit.grant.Actor {
			return errUnauthenticated
		}
		if e != nil || !logout {
			return e
		}
		if _, e = tx.Exec("DELETE FROM sessions WHERE digest=?", domain.Key("session.v1", sess.token)); e != nil {
			return e
		}
		return audit(tx, sess.User.ID, "logout", "session", sess.User.ID, now)
	})
	if e != nil {
		fail(w, e)
		return
	}
	if logout {
		cookie(w, sid, "", 1, http.SameSiteStrictMode)
		respond(w, 200, object{"revoked": true})
		return
	}
	c.completeLogin(w, r, sess.User.ID, sess.token)
}

const challengeSeconds = 300

func (c *Server) start(w http.ResponseWriter, r *http.Request) {
	if !c.authAllowed(r) {
		fail(w, errLimit)
		return
	}
	if decode(r, &struct{}{}) != nil {
		fail(w, domain.ErrInvalid)
		return
	}
	p := r.PathValue("provider")
	f, e := c.providers.Begin(p)
	if e != nil {
		fail(w, errMethod)
		return
	}
	token, now := rand.Text(), c.s.now().Unix()
	e = c.s.write(r.Context(), func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM challenges WHERE expires<=?", now); err != nil {
			return err
		}
		_, err := tx.Exec("INSERT INTO challenges VALUES(?,?,?,?,?,?)", domain.Key(f.State), p, domain.Key(token), f.Nonce, f.Verifier, now+challengeSeconds)
		return err
	})
	if e != nil {
		fail(w, e)
		return
	}
	cookie(w, challenge, token, now+challengeSeconds, http.SameSiteLaxMode)
	respond(w, 200, object{"authorization_url": f.URL})
}

// Never relay provider diagnostics, codes, state or identifiers to the UI.
func (c *Server) callbackDenied(w http.ResponseWriter, r *http.Request) {
	if c.ui != nil && strings.Contains(r.Header.Get("Accept"), "text/html") {
		http.Redirect(w, r, "/#identity-retry", http.StatusSeeOther)
		return
	}
	fail(w, errUnauthenticated)
}

// A well-formed refusal consumes its own challenge just like a successful
// response. Ambiguous callbacks cannot choose which flow to cancel.
func (c *Server) rejectResponse(name string, v url.Values) bool {
	if v.Has("error") {
		return true
	}
	if !v.Has("iss") {
		return false
	}
	d, ok := c.providers.(interface{ AcceptsIssuer(string, string) bool })
	return !ok || !d.AcceptsIssuer(name, v.Get("iss"))
}

func (c *Server) callback(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		fail(w, errUnauthenticated)
		return
	}
	if !c.authAllowed(r) {
		fail(w, errLimit)
		return
	}
	v, parseErr := url.ParseQuery(r.URL.RawQuery)
	cookies := r.CookiesNamed(challenge)
	success := len(v["code"]) == 1 && v.Get("code") != "" && len(v.Get("code")) <= 4096 && !v.Has("error")
	refusal := len(v["error"]) == 1 && v.Get("error") != "" && !v.Has("code")
	if parseErr != nil || len(cookies) != 1 || len(v["state"]) != 1 || v.Get("state") == "" || len(v.Get("state")) > 128 ||
		(!success && !refusal) ||
		len(v["iss"]) > 1 || v.Has("iss") && v.Get("iss") == "" {
		fail(w, errUnauthenticated)
		return
	}
	if strings.HasPrefix(cookies[0].Value, linkCookiePrefix) {
		c.linkCallback(w, r, v, cookies[0].Value)
		return
	}
	// Consume exactly once before any exchange, including on provider failure.
	provider := r.PathValue("provider")
	var nonce, verifier string
	var expires int64
	err := c.s.db.QueryRowContext(r.Context(), "DELETE FROM challenges WHERE state_hash=? AND cookie_hash=? AND provider=? AND expires>? RETURNING nonce,verifier,expires",
		domain.Key(v.Get("state")), domain.Key(cookies[0].Value), provider, c.s.now().Unix()).Scan(&nonce, &verifier, &expires)
	if err != nil {
		fail(w, errUnauthenticated)
		return
	}
	cookie(w, challenge, "", 1, http.SameSiteLaxMode)
	if c.rejectResponse(provider, v) {
		c.callbackDenied(w, r)
		return
	}
	identity, e := c.providers.Finish(r.Context(), provider, v.Get("code"), nonce, verifier)
	if e != nil || !c.acceptsIdentity(provider, identity) || v.Has("iss") && v.Get("iss") != identity.Issuer {
		c.callbackDenied(w, r)
		return
	}
	sess, err := c.s.issueSession(r.Context(), "", "", &verifiedLogin{provider, identity, expires})
	if err != nil {
		c.callbackDenied(w, r)
		return
	}
	telemetry.Bind(r.Context(), loginAnchor(provider, sess.User.ID, domain.Key(identity), sess.Deadline-maxSeconds))
	sendSession(w, r, sess, nil)
}
