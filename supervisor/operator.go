//go:build linux

package supervisor

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/worker"
	"github.com/obahamondev/Minka/internal/workspace"
)

// Settings contains an operator trust anchor, never the signing key or a
// provider credential. The launcher is an immutable platform executable.
type Settings struct {
	LedgerDir, AuthoritySocket, Launcher, LauncherDigest, CgroupRoot string
	PublicKey                                                        []byte
}

// Challenge carries the exact checked request and immutable installation pin
// to the operator's independently authenticated, local authority.
type Challenge struct {
	Protocol, Installation string
	Request                Request
}

// Digest binds an operator decision to the exact typed request.
func (q Challenge) Digest() string { return domain.Key(q) }

// Grant is signed over the exact bytes of Body in signedGrant. The challenge
// digest includes the nonce, account alias, requested action and all its data.
type Grant struct {
	ChallengeDigest                                                             string
	Expires, LeaseUntil, ReviewExpires                                          int64
	Run, Ticket, ApprovalSubject, ApproverRole                                  string
	Authorized, WorkerIsolated, ModelTransport, AccountAuthorized, CheckerReady bool
	IncludedOnly, BudgetApproved, Quiescent                                     bool
}

type signedGrant struct {
	Body      json.RawMessage
	Signature []byte
}

// Operator is the Linux pilot backend. A permission is short-lived. Launch
// reservations and negative outcomes deliberately outlive this process.
type Operator struct {
	cfg      Settings
	profile  Profile
	ledger   *sql.DB
	launcher *os.File
	mu       sync.Mutex
	pending  map[string]time.Time
}

var _ Backend = (*Operator)(nil)

func private(path string, kind os.FileMode) bool {
	actual, e := filepath.EvalSymlinks(path)
	if e != nil || !filepath.IsAbs(path) || path == "/" || actual != path {
		return false
	}
	st, e := os.Lstat(path)
	return e == nil && st.Mode().Type() == kind && st.Mode().Perm()&0077 == 0 && st.Sys().(*syscall.Stat_t).Uid == uint32(os.Geteuid()) && (kind != 0 || st.Sys().(*syscall.Stat_t).Nlink == 1)
}
func overlap(a, b string) bool {
	return a == b || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/")
}

func settings(file string, p Profile) (Settings, error) {
	var c Settings
	if !private(file, 0) || !privateParent(file) {
		return c, domain.ErrDenied
	}
	f, e := os.OpenFile(file, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if e != nil {
		return c, domain.ErrDenied
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, 8193))
	if e != nil || len(b) > 8192 || domain.Strict(b, &c) != nil || len(c.PublicKey) != ed25519.PublicKeySize || !domain.Digest(c.LauncherDigest) || !private(c.LedgerDir, os.ModeDir) || !filepath.IsAbs(c.AuthoritySocket) || filepath.Clean(c.AuthoritySocket) != c.AuthoritySocket || !privateParent(c.AuthoritySocket) || c.AuthoritySocket == p.Socket || !private(p.WorkDir, os.ModeDir) {
		return c, domain.ErrDenied
	}
	roots := []string{p.WorkDir, p.CheckerRoot, c.LedgerDir, c.CgroupRoot}
	for i, dir := range roots {
		if !filepath.IsAbs(dir) || dir == "/" || dir != filepath.Clean(dir) {
			return c, domain.ErrDenied
		}
		for _, other := range append([]string{file, c.AuthoritySocket, p.Socket, c.Launcher}, roots[i+1:]...) {
			if overlap(dir, other) {
				return c, domain.ErrDenied
			}
		}
	}
	return c, nil
}

// Install fails closed before creating a controller socket. It never performs
// a login, imports a host home directory or starts an agent to test access.
func Install(ctx context.Context, profileFile, settingsFile string) (*Server, *Operator, error) {
	if os.Geteuid() == 0 {
		return nil, nil, domain.ErrDenied
	}
	p, e := worker.Read(profileFile)
	if e != nil {
		return nil, nil, domain.ErrDenied
	}
	c, e := settings(settingsFile, p)
	if e != nil {
		return nil, nil, e
	}
	if e = workspace.Probe(ctx); e != nil {
		return nil, nil, e
	}
	if !checkerReady(p.CheckerRoot) || !delegated(c.CgroupRoot) {
		return nil, nil, workspace.ErrIsolation
	}
	f, e := pinnedLauncher(c)
	if e != nil {
		return nil, nil, e
	}
	db, e := openLedger(ctx, c.LedgerDir)
	if e != nil {
		f.Close()
		return nil, nil, e
	}
	o := &Operator{cfg: c, profile: p, ledger: db, launcher: f, pending: make(map[string]time.Time)}
	s, e := Listen(profileFile, o)
	if e != nil || s.profile != p {
		if s != nil {
			s.Close()
		}
		o.Close()
		return nil, nil, domain.ErrDenied
	}
	return s, o, nil
}
func (o *Operator) Close() error {
	o.launcher.Close()
	return o.ledger.Close()
}

func (o *Operator) challenge(r Request) Challenge {
	return Challenge{"minka.operator.v1", domain.Key(o.profile, o.cfg.LauncherDigest, o.cfg.CgroupRoot), r}
}

// The local socket authenticates the peer UID. A separate key, absent from
// the controller and worker, authenticates the operator's current decision.
func (o *Operator) ask(ctx context.Context, q Challenge) (Grant, error) {
	var g Grant
	path := o.cfg.AuthoritySocket
	if !privateParent(path) || !private(path, os.ModeSocket) {
		return g, domain.ErrDenied
	}
	d := net.Dialer{Timeout: time.Second}
	c, e := d.DialContext(ctx, "unix", path)
	if e != nil {
		return g, domain.ErrDenied
	}
	defer c.Close()
	until := time.Now().Add(2 * time.Second)
	if t, ok := ctx.Deadline(); ok && t.Before(until) {
		until = t
	}
	if !worker.SamePeer(c.(*net.UnixConn)) || c.SetDeadline(until) != nil || json.NewEncoder(c).Encode(q) != nil {
		return g, domain.ErrDenied
	}
	raw, e := bufio.NewReaderSize(c, 8192).ReadSlice('\n')
	if e != nil || ctx.Err() != nil {
		return g, domain.ErrDenied
	}
	return verifyGrant(raw, q, o.cfg.PublicKey, time.Now().Unix())
}

func verifyGrant(raw []byte, q Challenge, key ed25519.PublicKey, now int64) (Grant, error) {
	var g Grant
	var envelope signedGrant
	if q.Protocol != "minka.operator.v1" || !domain.Digest(q.Installation) || !validAction(q.Request) ||
		len(key) != ed25519.PublicKeySize || len(raw) > 8192 || domain.Strict(raw, &envelope) != nil ||
		!ed25519.Verify(key, append([]byte("minka.operator.grant.v1\n"), envelope.Body...), envelope.Signature) ||
		domain.Strict(envelope.Body, &g) != nil || g.ChallengeDigest != q.Digest() || !g.Authorized || g.Expires <= now || g.Expires > now+180 {
		return Grant{}, domain.ErrDenied
	}
	r := q.Request
	if r.Action == "probe" {
		g.AccountAuthorized = g.AccountAuthorized && g.IncludedOnly && g.BudgetApproved
		return g, nil
	}
	if !g.WorkerIsolated || !g.CheckerReady || !g.AccountAuthorized || !g.ModelTransport || !g.IncludedOnly || !g.BudgetApproved {
		return Grant{}, domain.ErrDenied
	}
	if r.Action == "preflight" {
		return g, nil
	}
	if !domain.Digest(g.Run) || !domain.Digest(g.Ticket) {
		return Grant{}, domain.ErrDenied
	}
	switch r.Action {
	case "admit":
		if r.Ticket != g.Ticket {
			return Grant{}, domain.ErrDenied
		}
	case "decide":
		if g.ApproverRole != "spec-reviewer" || r.Decision.Run != g.Run || r.Decision.Subject != g.ApprovalSubject || g.ReviewExpires <= now || g.ReviewExpires > now+900 {
			return Grant{}, domain.ErrDenied
		}
	case "open", "check", "seal":
		if r.Action == "seal" && !g.Quiescent {
			return Grant{}, domain.ErrDenied
		}
		// Allow the full bounded checker timeout plus setup within the grant.
		if r.Action == "check" && g.Expires < now+125 {
			return Grant{}, domain.ErrDenied
		}
		if g.LeaseUntil < g.Expires || g.LeaseUntil > now+180 || (r.Scope != nil && g.Run != r.Scope.Run) || (r.Check != nil && g.Run != r.Check.Run) {
			return Grant{}, domain.ErrDenied
		}
	default:
		return Grant{}, domain.ErrDenied
	}
	return g, nil
}

func (o *Operator) Authorize(ctx context.Context, r Request) (Permit, error) {
	if !matchesProfile(o.profile, r, time.Now().Unix()) || o.launcher == nil || !immutable(o.launcher, false) ||
		!checkerReady(o.profile.CheckerRoot) || !delegated(o.cfg.CgroupRoot) {
		return Permit{}, domain.ErrDenied
	}
	q := o.challenge(r)
	g, e := o.ask(ctx, q)
	if e != nil {
		return Permit{}, e
	}
	now := time.Now().Unix()
	if e = o.record(ctx, r, g, now); e != nil {
		return Permit{}, e
	}
	deadline := time.Unix(g.Expires, 0)
	if r.Action == "open" || r.Action == "preflight" || r.Action == "seal" {
		o.mu.Lock()
		defer o.mu.Unlock()
		for k, expires := range o.pending {
			if expires.Unix() <= now {
				delete(o.pending, k)
			}
		}
		if len(o.pending) >= 16 {
			return Permit{}, domain.ErrBusy
		}
		o.pending[domain.Key(r)] = deadline
	}
	return Permit{Deadline: deadline, WorkerIsolated: g.WorkerIsolated, CheckerReady: g.CheckerReady, AccountAuthorized: g.AccountAuthorized, ModelTransport: g.ModelTransport}, nil
}

func (o *Operator) consume(r Request) (time.Time, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	key := domain.Key(r)
	until, ok := o.pending[key]
	delete(o.pending, key)
	return until, ok && time.Now().Before(until)
}
