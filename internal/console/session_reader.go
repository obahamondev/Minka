package console

import (
	"bytes"
	"context"
	"crypto/tls"
	"database/sql"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
)

// Reserved for an operator-provided one-issue reader. A file must never
// satisfy this reference, even if an old token is left in a registration.
const sessionRef = "github-session.ref"

type sessionReader struct {
	grant trackerGrant
	mu    sync.RWMutex
	key   []byte
}

func (b *TrackerBindings) readerSession() *sessionReader {
	if b == nil {
		return nil
	}
	return b.session
}

func unusedReader(dir string) (*TrackerBindings, trackerGrant, error) {
	fail := func() (*TrackerBindings, trackerGrant, error) { return nil, trackerGrant{}, domain.ErrDenied }
	b, err := OpenTrackerBindings(dir)
	if err != nil || b == nil || len(b.grants) != 1 {
		return fail()
	}
	var g trackerGrant
	for _, only := range b.grants {
		g = only
	}
	if g.Issue == nil || g.Read != sessionRef || g.ShowTitles || !g.active(time.Now().Unix()) ||
		g.Issue.Until-g.Issue.Issued > 1800 || g.Create != "" {
		return fail()
	}
	if _, err = os.Lstat(filepath.Join(b.path, sessionRef)); !os.IsNotExist(err) {
		return fail()
	}
	if _, err = os.Lstat(filepath.Join(b.path, "reader.used")); !os.IsNotExist(err) {
		return fail()
	}
	return b, g, nil
}

// InspectReaderStore checks only the declared TEST metadata and the stopped
// SQLite schema, ownership and scope. No enrollment, login, migration or key.
func InspectReaderStore(ctx context.Context, dir, control string) error {
	_, g, err := unusedReader(dir)
	if err != nil {
		return err
	}
	root, err := snapshotRoot(control)
	if err != nil {
		return err
	}
	lock, err := lockRoot(root, true)
	if err != nil {
		return err
	}
	defer lock.Close()
	file := filepath.Join(root, "console.sqlite")
	if err = checkControl(ctx, file, false); err != nil {
		return err
	}
	db, err := sql.Open("sqlite3", frozenURI(file))
	if err != nil {
		return err
	}
	defer db.Close()
	return checkReaderOwner(ctx, db, g)
}

func checkReaderOwner(ctx context.Context, db *sql.DB, g trackerGrant) error {
	var ok bool
	if db.QueryRowContext(ctx, `SELECT
 (SELECT count(*) FROM users)=1 AND (SELECT count(*) FROM projects)=1 AND
 (SELECT count(*) FROM workspaces)=1 AND
 EXISTS(SELECT 1 FROM projects p JOIN workspaces w ON w.id=p.workspace
 JOIN members m ON m.workspace=w.id AND w.owner_id=m.user_id
 WHERE p.workspace=? AND p.id=? AND m.user_id=? AND m.role='owner') AND
 NOT EXISTS(SELECT 1 FROM sessions WHERE expires>?)`, g.Workspace, g.Project, g.Actor, time.Now().Unix()).Scan(&ok) != nil || !ok {
		return domain.ErrDenied
	}
	var version int
	if err := db.QueryRowContext(ctx, "SELECT version FROM projects WHERE workspace=? AND id=?", g.Workspace, g.Project).Scan(&version); err != nil || version < 0 {
		return domain.ErrDenied
	}
	if version == 0 {
		return nil
	}
	var raw []byte
	var cfg Config
	if db.QueryRowContext(ctx, "SELECT config FROM plans WHERE workspace=? AND project=? AND version=?", g.Workspace, g.Project, version).Scan(&raw) != nil ||
		domain.Strict(raw, &cfg) != nil || !readerPolicy(g, cfg) {
		return domain.ErrStale
	}
	return nil
}

func readerPolicy(g trackerGrant, cfg Config) bool {
	return cfg.Approval == "manual" && cfg.Target == "local" && cfg.MaxCloudUSD == 0 && cfg.Tracker == "github" && cfg.Scope == g.Scope && cfg.Binding == g.Alias && cfg.Repository == g.Scope && cfg.Branch == g.Branch && cfg.Base == g.Base
}

// OpenSessionReader requires a fresh, private registration and a private pipe.
// The reader never writes the key to a file or falls back to another reference.
// The caller closes this registration when its loopback listener stops.
func OpenSessionReader(dir string, pipe *os.File) (*TrackerBindings, time.Time, error) {
	fail := func() (*TrackerBindings, time.Time, error) { return nil, time.Time{}, domain.ErrDenied }
	b, g, err := unusedReader(dir)
	if err != nil || pipe == nil {
		return fail()
	}
	st, err := pipe.Stat()
	if err != nil || st.Mode()&os.ModeNamedPipe == 0 {
		return fail()
	}
	raw, err := io.ReadAll(io.LimitReader(pipe, 258))
	defer clear(raw)
	key := bytes.TrimSuffix(raw, []byte{10})
	if err != nil || len(key) < 20 || len(key) > 256 || !bytes.HasPrefix(key, []byte("github_pat_")) {
		return fail()
	}
	for _, c := range key {
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_') {
			return fail()
		}
	}
	// A second process must not inherit an old probe even if the operator
	// reuses the exact command. Claim only this dedicated session directory.
	claimed, err := os.OpenFile(filepath.Join(b.path, "reader.used"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return fail()
	}
	if claimed.Close() != nil || !g.active(time.Now().Unix()) {
		return fail()
	}
	b.session = &sessionReader{grant: g, key: bytes.Clone(key)}
	// A scoped reader must never inherit an HTTP proxy or credentials from
	// the host. The standard certificate and hostname checks remain active.
	b.transport = &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}, DisableKeepAlives: true}
	return b, time.Unix(g.Issue.Until, 0), nil
}

func (b *TrackerBindings) CloseSessionReader() {
	if r := b.readerSession(); r != nil {
		r.mu.Lock()
		defer r.mu.Unlock()
		clear(r.key)
		r.key = nil
	}
}

func (b *TrackerBindings) sessionAccess(g trackerGrant, resolve bool) ([]byte, bool) {
	r := b.readerSession()
	if r == nil || r.grant.pin() != g.pin() || !g.active(time.Now().Unix()) {
		return nil, false
	}
	if _, err := os.Lstat(filepath.Join(b.path, sessionRef)); !os.IsNotExist(err) {
		return nil, false
	}
	// The owner can withdraw authority by removing the private registration.
	current, err := OpenTrackerBindings(b.path)
	if err != nil || current == nil || len(current.grants) != 1 || current.grants[g.key()].pin() != g.pin() {
		return nil, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if len(r.key) == 0 {
		return nil, false
	}
	if resolve {
		return bytes.Clone(r.key), true
	}
	return nil, true
}

func (r *sessionReader) allowsOrigin(origin string, providers Providers) bool {
	u, err := url.Parse(origin)
	return err == nil && u.Scheme == "https" && u.Hostname() == "127.0.0.1" && u.Port() != "" && len(providers.Names()) == 0
}

// The browser can sign into its existing Minka account and import the selected
// observation. Refuse other writes, including role changes and approval actions.
func (r *sessionReader) allows(method, path string) bool {
	if path == api+"/auth/logout" && method == "POST" {
		return true
	}
	if !r.grant.active(time.Now().Unix()) {
		return false
	}
	workspace := api + "/workspaces/" + r.grant.Workspace
	project := workspace + "/projects/" + r.grant.Project
	if method == "GET" {
		switch path {
		case "/", "/healthz", "/readyz", "/favicon.svg", api + "/capabilities", api + "/session", api + "/onboarding", api + "/workspaces", workspace + "/projects", workspace + "/members":
			return true
		}
		if strings.HasPrefix(path, "/_minka/") {
			return true
		}
		tail, ok := strings.CutPrefix(path, project+"/")
		if !ok {
			return false
		}
		switch tail {
		case "snapshot", "guardrails", "connection", "events", "inbox", "inbox/index", "metrics", "timeline", "tracker/sync", "tracker/bindings", "tickets/preview":
			return true
		}
		ticket, detail, _ := strings.Cut(strings.TrimPrefix(tail, "tickets/"), "/")
		if !strings.HasPrefix(tail, "tickets/") || len(ticket) != 26 || !slug.MatchString(ticket) {
			return false
		}
		switch detail {
		case "", "activity", "thread", "revisions", "governance":
			return true
		}
		return false
	}
	if method != "POST" {
		return false
	}
	switch path {
	case api + "/auth/login", api + "/auth/renew", workspace + "/select", project + "/select", project + "/configure", project + "/connection", project + "/tracker/sync", project + "/tracker/imports/preview", project + "/tracker/imports":
		return true
	}
	return false
}

// OpenReaderStore is deliberately restricted to an existing, stopped,
// single-owner TEST installation. No bootstrap, schema migration or reuse
// of another live session takes place on this path.
func (b *TrackerBindings) OpenReaderStore(ctx context.Context, dir string) (*Store, error) {
	r := b.readerSession()
	if r == nil || !b.available(sessionRef) {
		return nil, domain.ErrDenied
	}
	root, err := snapshotRoot(dir)
	if err != nil {
		return nil, err
	}
	lock, err := lockRoot(root, true)
	if err != nil {
		return nil, err
	}
	file := filepath.Join(root, "console.sqlite")
	if err = checkControl(ctx, file, false); err != nil {
		lock.Close()
		return nil, err
	}
	u := url.URL{Scheme: "file", Path: file, RawQuery: "mode=rw&_foreign_keys=on&_busy_timeout=5000&_synchronous=FULL&_txlock=immediate"}
	db, err := sql.Open("sqlite3", u.String())
	if err != nil {
		lock.Close()
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{reader: r, db: db, root: root, lock: lock, now: time.Now}
	if err := checkReaderOwner(ctx, db, r.grant); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

// The exclusive lock and empty-session precondition make these sessions
// specific to this reader. Never revoke sessions in another installation.
func (b *TrackerBindings) EndReaderStore(s *Store) error {
	r := b.readerSession()
	if r == nil || s == nil || s.reader != r {
		return domain.ErrDenied
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return s.write(ctx, func(tx *sql.Tx) error {
		at := s.now().Unix()
		res, err := tx.Exec("DELETE FROM sessions WHERE user_id=? AND expires>?", r.grant.Actor, at)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil
		}
		return audit(tx, r.grant.Actor, "reader_closed", "session", r.grant.pin(), at)
	})
}
