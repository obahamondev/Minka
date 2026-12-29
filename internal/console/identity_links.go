package console

import (
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"slices"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/loginprovider"
)

// A link callback can use the Lax flow cookie during a cross-site return.
// Only the same Strict session may subsequently inspect and confirm it.
const linkCookiePrefix = "link."

type linkRequest struct {
	id, session, user, provider string
	expires                     int64
	identity                    loginprovider.Identity
}

func (l linkRequest) confirmation(s session) string {
	return domain.Key("link.confirm.v1", s.token, l.id, l.user, l.provider, l.identity, l.expires)
}

func (c *Server) linkStart(w http.ResponseWriter, r *http.Request) {
	if !c.authAllowed(r) {
		fail(w, errLimit)
		return
	}
	p := r.PathValue("provider")
	var prior session
	err := c.s.write(r.Context(), func(tx *sql.Tx) error {
		var e error
		prior, e = authenticate(tx, r, c.s.now().Unix())
		return e
	})
	if err != nil {
		fail(w, err)
		return
	}
	if !slices.Contains(c.providers.Names(), p) {
		fail(w, errMethod)
		return
	}
	if !c.allow("account:"+domain.Key(prior.User.Name), 8) {
		fail(w, errLimit)
		return
	}

	// Deliberately outside the idempotent command cache and SQL transaction.
	// Neither the password nor any password-derived request hash is persisted.
	var input struct {
		Password string `json:"password"`
	}
	if decode(r, &input) != nil || input.Password == "" || len(input.Password) > 1024 {
		fail(w, errUnauthenticated)
		return
	}
	select {
	case c.logins <- struct{}{}:
	default:
		fail(w, errLimit)
		return
	}
	password := []byte(input.Password)
	input.Password = ""
	user, err := c.s.credential(r.Context(), prior.User.Name, password)
	clear(password)
	<-c.logins
	if err != nil || user.ID != prior.User.ID {
		fail(w, errUnauthenticated)
		return
	}

	var flow loginprovider.Flow
	if dir, ok := c.providers.(interface {
		BeginLink(string) (loginprovider.Flow, error)
	}); ok {
		flow, err = dir.BeginLink(p)
	} else {
		flow, err = c.providers.Begin(p)
	}
	if err != nil || flow.State == "" || flow.Verifier == "" || flow.URL == "" {
		fail(w, errMethod)
		return
	}
	token := linkCookiePrefix + rand.Text()
	var expires int64
	err = c.s.write(r.Context(), func(tx *sql.Tx) error {
		now := c.s.now().Unix()
		active, e := authenticate(tx, r, now)
		if e != nil {
			return e
		}
		if active.User.ID != prior.User.ID || active.token != prior.token {
			return domain.ErrDenied
		}
		digest := domain.Key("session.v1", active.token)
		expires = min(now+300, active.Expires, active.Deadline)
		if _, e = tx.Exec("DELETE FROM identity_links WHERE session_digest=? OR expires<=?", digest, now); e != nil {
			return e
		}
		_, e = tx.Exec(`INSERT INTO identity_links(session_digest,user_id,provider,request_id,expires,phase,state_hash,cookie_hash,nonce,verifier)
 VALUES(?,?,?,?,?,'started',?,?,?,?)`, digest, active.User.ID, p, rand.Text(), expires, domain.Key("link.state", flow.State), domain.Key("link.cookie", token), flow.Nonce, flow.Verifier)
		if e != nil {
			return e
		}
		return audit(tx, user.ID, "link_started", "identity", domain.Key(p), now)
	})
	if err != nil {
		fail(w, err)
		return
	}
	cookie(w, challenge, token, expires, http.SameSiteLaxMode)
	respond(w, 200, object{"authorization_url": flow.URL, "expires": expires})
}

// Atomically consume the PKCE verifier and nonce before contacting the
// provider. Revoke, logout, renewal and a superseding flow invalidate the row.
func (c *Server) linkCallback(w http.ResponseWriter, r *http.Request, v url.Values, token string) {
	l := linkRequest{provider: r.PathValue("provider")}
	denied := c.rejectResponse(l.provider, v)
	var verifier, nonce string
	err := c.s.write(r.Context(), func(tx *sql.Tx) error {
		now := c.s.now().Unix()
		e := tx.QueryRow(`SELECT l.request_id,l.session_digest,l.user_id,l.expires,l.verifier,l.nonce FROM identity_links l
 JOIN sessions s ON s.digest=l.session_digest AND s.user_id=l.user_id
 WHERE l.provider=? AND l.phase='started' AND l.state_hash=? AND l.cookie_hash=? AND l.expires>? AND s.expires>? AND s.deadline>?`,
			l.provider, domain.Key("link.state", v.Get("state")), domain.Key("link.cookie", token), now, now, now).Scan(&l.id, &l.session, &l.user, &l.expires, &verifier, &nonce)
		if e != nil {
			return e
		}
		if cookies := r.CookiesNamed(sid); len(cookies) > 1 || len(cookies) == 1 && domain.Key("session.v1", cookies[0].Value) != l.session {
			return domain.ErrDenied
		}
		if denied {
			if _, e = tx.Exec("DELETE FROM identity_links WHERE request_id=?", l.id); e != nil {
				return e
			}
			return audit(tx, l.user, "link_cancelled", "identity", domain.Key(l.provider), now)
		}
		_, e = tx.Exec("UPDATE identity_links SET phase='exchanging',nonce=NULL,verifier=NULL,cookie_hash=NULL,state_hash=NULL WHERE request_id=?", l.id)
		return e
	})
	if err != nil {
		fail(w, errUnauthenticated)
		return
	}
	cookie(w, challenge, "", 1, http.SameSiteLaxMode)
	if denied {
		c.callbackDenied(w, r)
		return
	}
	l.identity, err = c.providers.Finish(r.Context(), l.provider, v.Get("code"), nonce, verifier)
	if err != nil || !c.acceptsIdentity(l.provider, l.identity) || v.Has("iss") && v.Get("iss") != l.identity.Issuer {
		c.callbackDenied(w, r)
		return
	}
	err = c.s.write(r.Context(), func(tx *sql.Tx) error {
		now := c.s.now().Unix()
		res, e := tx.Exec(`UPDATE identity_links SET phase='pending',issuer=?,subject=?
 WHERE request_id=? AND session_digest=? AND user_id=? AND provider=? AND phase='exchanging' AND expires>?
 AND EXISTS(SELECT 1 FROM sessions WHERE digest=? AND user_id=? AND expires>? AND deadline>?)`,
			l.identity.Issuer, l.identity.Subject, l.id, l.session, l.user, l.provider, now, l.session, l.user, now, now)
		if e != nil {
			return e
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return errUnauthenticated
		}
		return audit(tx, l.user, "link_pending", "identity", domain.Key(l.provider, l.id), now)
	})
	if err != nil {
		fail(w, errUnauthenticated)
		return
	}
	// No session issuance or account lookup on a linking callback.
	http.Redirect(w, r, api+"/auth/complete", http.StatusSeeOther)
}

func pendingIdentity(tx *sql.Tx, s session, now int64) (linkRequest, error) {
	l := linkRequest{session: domain.Key("session.v1", s.token), user: s.User.ID}
	e := tx.QueryRow(`SELECT request_id,provider,issuer,subject,expires FROM identity_links
 WHERE session_digest=? AND user_id=? AND phase='pending' AND expires>?`, l.session, l.user, now).Scan(&l.id, &l.provider, &l.identity.Issuer, &l.identity.Subject, &l.expires)
	if e == nil && !loginprovider.ValidForProvider(l.provider, l.identity) {
		e = domain.ErrCorrupt
	}
	return l, e
}

func (c *Server) acceptsIdentity(provider string, id loginprovider.Identity) bool {
	if dir, ok := c.providers.(interface {
		Accepts(string, loginprovider.Identity) bool
	}); ok {
		return dir.Accepts(provider, id)
	}
	return loginprovider.ValidForProvider(provider, id)
}

func (c *Server) links(w http.ResponseWriter, r *http.Request) {
	options := []object{}
	err := c.s.write(r.Context(), func(tx *sql.Tx) error {
		now := c.s.now().Unix()
		active, e := authenticate(tx, r, now)
		if e != nil {
			return e
		}
		l, e := pendingIdentity(tx, active, now)
		if e != nil && !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		names := c.providers.Names()
		linked := map[string]bool{}
		rows, e := tx.Query("SELECT issuer,subject FROM identities WHERE user_id=?", active.User.ID)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var id loginprovider.Identity
			if e = rows.Scan(&id.Issuer, &id.Subject); e != nil {
				return e
			}
			for _, p := range names {
				if c.acceptsIdentity(p, id) {
					linked[p] = true
				}
			}
		}
		if e = rows.Err(); e != nil {
			return e
		}
		for _, p := range names {
			info := object{"provider": p, "linked": linked[p]}
			if l.provider == p && c.acceptsIdentity(p, l.identity) {
				hint := "••••"
				if n := len(l.identity.Subject); n >= 8 {
					hint += l.identity.Subject[n-4:]
				}
				info["pending"] = object{"confirmation_id": l.confirmation(active), "expires": l.expires, "subject_hint": hint}
			}
			options = append(options, info)
		}
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	respond(w, 200, object{"providers": options})
}

// A valid confirmation can only insert an unused issuer/subject. The unique
// keys also prevent replacing an existing link or claiming another account.
func (c *Server) linkConfirm(w http.ResponseWriter, r *http.Request) {
	if !c.authAllowed(r) {
		fail(w, errLimit)
		return
	}
	p := r.PathValue("provider")
	var input struct {
		ID string `json:"confirmation_id"`
	}
	if decode(r, &input) != nil || !domain.Digest(input.ID) {
		fail(w, domain.ErrInvalid)
		return
	}
	var linked bool
	err := c.s.write(r.Context(), func(tx *sql.Tx) error {
		now := c.s.now().Unix()
		active, e := authenticate(tx, r, now)
		if e != nil {
			return e
		}
		l, e := pendingIdentity(tx, active, now)
		if errors.Is(e, sql.ErrNoRows) {
			return domain.ErrStale
		}
		if e != nil {
			return e
		}
		if l.provider != p || !slices.Contains(c.providers.Names(), p) || !c.acceptsIdentity(p, l.identity) || subtle.ConstantTimeCompare([]byte(l.confirmation(active)), []byte(input.ID)) != 1 {
			return domain.ErrStale
		}
		if _, e = tx.Exec("DELETE FROM identity_links WHERE request_id=?", l.id); e != nil {
			return e
		}
		res, e := tx.Exec("INSERT INTO identities(issuer,subject,user_id) VALUES(?,?,?) ON CONFLICT DO NOTHING", l.identity.Issuer, l.identity.Subject, l.user)
		if e != nil {
			return e
		}
		n, e := res.RowsAffected()
		if e != nil {
			return e
		}
		linked = n == 1
		action := "link_rejected"
		if linked {
			action = "identity_linked"
		}
		return audit(tx, l.user, action, "identity", domain.Key(l.identity), now)
	})
	if err != nil {
		fail(w, err)
		return
	}
	if !linked {
		fail(w, domain.ErrConflict)
		return
	}
	respond(w, 200, object{"provider": p, "linked": true})
}
