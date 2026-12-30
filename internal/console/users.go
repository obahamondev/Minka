package console

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/loginprovider"
	"golang.org/x/crypto/argon2"
)

var userName = regexp.MustCompile("^[a-z][a-z0-9_.-]{2,62}$")

type User struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func derive(password, salt []byte) []byte {
	// Format v1. Parameter changes require a new verifier version.
	return argon2.IDKey(password, salt, 3, 64*1024, 2, 32)
}

// CreateUser is an operator-only entry point. No open registration route exists.
// The first account must be initialized explicitly. Subsequent users get no
// membership until an existing workspace owner grants it.
func (s *Store) CreateUser(ctx context.Context, name string, password []byte, bootstrap bool) (User, error) {
	name = strings.ToLower(name)
	if !userName.MatchString(name) || !utf8.Valid(password) || utf8.RuneCount(password) < 12 || len(password) > 1024 {
		return User{}, domain.ErrInvalid
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return User{}, err
	}
	verifier := derive(password, salt)
	defer clear(verifier)
	u := User{rand.Text(), name}
	now := s.now().Unix()
	err := s.write(ctx, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRow("SELECT COUNT(*) FROM users").Scan(&n); err != nil {
			return err
		}
		if (n == 0) != bootstrap {
			return domain.ErrConflict
		}
		if _, e := tx.Exec("INSERT INTO users(id,name,salt,verifier,created) VALUES(?,?,?,?,?)", u.ID, u.Name, salt, verifier, now); e != nil {
			return domain.ErrConflict
		}
		action := "provision"
		if bootstrap {
			action = "bootstrap"
		}
		return audit(tx, u.ID, action, "operator", u.ID, now)
	})
	if err != nil {
		return User{}, err
	}
	return u, nil
}

var errCredentialRead = errors.New("account store unavailable")

func (s *Store) credential(ctx context.Context, name string, password []byte) (User, error) {
	var salt, want []byte
	var u User
	e := s.db.QueryRowContext(ctx, "SELECT id,name,salt,verifier FROM users WHERE name=?", strings.ToLower(name)).Scan(&u.ID, &u.Name, &salt, &want)
	valid := e == nil && len(salt) == 16 && len(want) == 32
	if !valid {
		salt = make([]byte, 16)
		want = make([]byte, 32)
	}
	got := derive(password, salt)
	defer clear(got)
	defer clear(want)
	// Keep absent and rejected accounts indistinguishable. A storage
	// fault must still do the same derivation and return the same HTTP 401.
	match := subtle.ConstantTimeCompare(got, want)
	if !valid && !errors.Is(e, sql.ErrNoRows) {
		return User{}, errCredentialRead
	}
	if match != 1 || !valid {
		return User{}, domain.ErrDenied
	}
	return u, nil
}

func (s *Store) Revoke(ctx context.Context, name string) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		var uid string
		if e := tx.QueryRow("SELECT id FROM users WHERE name=?", strings.ToLower(name)).Scan(&uid); e != nil {
			return domain.ErrDenied
		}
		if _, e := tx.Exec("DELETE FROM sessions WHERE user_id=?", uid); e != nil {
			return e
		}
		return audit(tx, uid, "operator_revoke", "operator", uid, s.now().Unix())
	})
}

const idleSeconds = 1800
const maxSeconds = 8 * 3600

type session struct {
	User     User   `json:"user"`
	CSRF     string `json:"csrf"`
	Expires  int64  `json:"expires"`
	Deadline int64  `json:"deadline"`
	token    string
}

type verifiedLogin struct {
	provider string
	identity loginprovider.Identity
	expires  int64
}

func (s *Store) issue(ctx context.Context, uid, old string) (session, error) {
	return s.issueSession(ctx, uid, old, nil)
}

// Resolve the link, recheck the original deadline after the exchange, and
// commit the session and audit events in one transaction.
func (s *Store) issueSession(ctx context.Context, uid, old string, login *verifiedLogin) (session, error) {
	return s.commitSession(ctx, uid, old, login, nil)
}

func (s *Store) commitSession(ctx context.Context, uid, old string, login *verifiedLogin, passwordFence *int64) (session, error) {
	r := session{token: rand.Text()}
	r.CSRF = domain.Key("csrf.v1", r.token)
	err := s.write(ctx, func(tx *sql.Tx) error {
		now := s.now().Unix()
		r.Expires, r.Deadline = now+idleSeconds, now+maxSeconds
		if passwordFence != nil {
			if uid == "" || old != "" || login != nil || *passwordFence < 0 {
				return domain.ErrDenied
			}
			var revoked bool
			if e := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM audit WHERE sequence>? AND actor=? AND action='operator_revoke')", *passwordFence, uid).Scan(&revoked); e != nil || revoked {
				return domain.ErrDenied
			}
		}
		if login != nil {
			if uid != "" || old != "" || now >= login.expires || !loginprovider.ValidForProvider(login.provider, login.identity) {
				return domain.ErrDenied
			}
			if e := tx.QueryRow("SELECT user_id FROM identities WHERE issuer=? AND subject=?", login.identity.Issuer, login.identity.Subject).Scan(&uid); e != nil {
				return domain.ErrDenied
			}
			// A sign-in challenge is anonymous until the provider returns.
			// Resolve the actor first, then fence its whole lifetime against
			// durable revocation, including after a restart. Equal UTC seconds
			// are ambiguous, so require a fresh challenge on the next second.
			var revoked bool
			if e := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM audit WHERE actor=? AND action='operator_revoke' AND occurred>=?)", uid, login.expires-challengeSeconds).Scan(&revoked); e != nil || revoked {
				return domain.ErrDenied
			}
			if e := audit(tx, uid, "login_"+login.provider, "identity", domain.Key(login.identity), now); e != nil {
				return e
			}
		}
		if old != "" {
			active, e := lookup(tx, old, now)
			if e != nil || active.User.ID != uid {
				return domain.ErrDenied
			}
			r.Deadline = active.Deadline
			r.Expires = min(r.Expires, r.Deadline)
			if _, e = tx.Exec("DELETE FROM sessions WHERE digest=?", domain.Key("session.v1", old)); e != nil {
				return e
			}
		}
		if e := tx.QueryRow("SELECT id,name FROM users WHERE id=?", uid).Scan(&r.User.ID, &r.User.Name); e != nil {
			return domain.ErrDenied
		}
		if _, e := tx.Exec("DELETE FROM sessions WHERE expires<=?", now); e != nil {
			return e
		}
		if _, e := tx.Exec("INSERT INTO sessions VALUES(?,?,?,?)", domain.Key("session.v1", r.token), uid, r.Expires, r.Deadline); e != nil {
			return e
		}
		action := "login"
		if old != "" {
			action = "renew"
		}
		return audit(tx, uid, action, "session", uid, now)
	})
	return r, err
}
func lookup(tx *sql.Tx, raw string, now int64) (session, error) {
	var a session
	if len(raw) < 24 || len(raw) > 128 {
		return a, errUnauthenticated
	}
	e := tx.QueryRow("SELECT u.id,u.name,s.expires,s.deadline FROM sessions s JOIN users u ON u.id=s.user_id WHERE s.digest=? AND s.expires>? AND s.deadline>?", domain.Key("session.v1", raw), now, now).Scan(&a.User.ID, &a.User.Name, &a.Expires, &a.Deadline)
	if errors.Is(e, sql.ErrNoRows) {
		return a, errUnauthenticated
	}
	a.token = raw
	a.CSRF = domain.Key("csrf.v1", raw)
	return a, e
}

var errUnauthenticated = errors.New("authentication required")
