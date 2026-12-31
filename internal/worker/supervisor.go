//go:build linux

// Package worker connects a portable Minka installation to its operator's
// credential and sandbox supervisor. It never reads provider credentials.
package worker

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/obahamondev/Minka/internal/agent"
	"github.com/obahamondev/Minka/internal/codexpilot"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/store"
	"github.com/obahamondev/Minka/internal/workspace"
)

const Protocol = "minka.supervisor.v1"

var ErrSupervisor = errors.New("worker supervisor unavailable or untrusted")
var ErrModel = errors.New("authorized model transport unavailable")
var ErrChecker = errors.New("independent checker unavailable")

type Profile struct {
	Project, Socket, WorkDir, Model, Effort, Account, WorkerDigest, CheckerRoot, CheckerDigest, Toolchain string
}

func owned(path string, kind os.FileMode) bool {
	if path == "/" || !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return false
	}
	real, e := filepath.EvalSymlinks(path)
	if e != nil || real != path {
		return false
	}
	info, e := os.Lstat(path)
	if e != nil || info.Mode().Type() != kind || info.Mode().Perm()&0077 != 0 {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Uid == uint32(os.Geteuid())
}

func Read(path string) (Profile, error) {
	var v Profile
	abs, e := filepath.Abs(path)
	if e != nil || !owned(abs, 0) {
		return v, domain.ErrDenied
	}
	file, e := os.OpenFile(abs, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if e != nil {
		return v, domain.ErrDenied
	}
	defer file.Close()
	info, e := file.Stat()
	if e != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Sys().(*syscall.Stat_t).Nlink != 1 || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return Profile{}, domain.ErrDenied
	}
	data, e := io.ReadAll(io.LimitReader(file, 16385))
	if e != nil || len(data) > 16384 || domain.Sensitive(data) || domain.Strict(data, &v) != nil || !v.valid() || within(abs, v.WorkDir) || within(abs, v.CheckerRoot) {
		return Profile{}, domain.ErrDenied
	}
	return v, nil
}
func within(path, base string) bool {
	return path == base || strings.HasPrefix(path, base+string(filepath.Separator))
}
func (p Profile) valid() bool {
	if !domain.ID(p.Project) || !domain.ID(p.Account) || !domain.ID(p.Model) || !domain.ID(p.Toolchain) || !domain.Digest(p.WorkerDigest) || !domain.Digest(p.CheckerDigest) || p.WorkerDigest == p.CheckerDigest {
		return false
	}
	if p.Effort != "low" && p.Effort != "medium" && p.Effort != "high" {
		return false
	}
	if within(p.Socket, p.WorkDir) || within(p.Socket, p.CheckerRoot) || within(p.WorkDir, p.CheckerRoot) || within(p.CheckerRoot, p.WorkDir) {
		return false
	}
	for _, s := range []string{p.Socket, p.WorkDir, p.CheckerRoot} {
		if !filepath.IsAbs(s) || filepath.Clean(s) != s || s == "/" {
			return false
		}
	}
	return true
}

// A supervisor receives a fixed action plus identity hashes. It must bind
// approvals to an authenticated operator and a current policy on its side.
type Request struct {
	Issued                                                                                           int64
	Protocol, Nonce, Action, Project, Account, Model, Effort, WorkerDigest, CheckerDigest, Toolchain string
	Ticket, Policy                                                                                   string
	Decision                                                                                         *store.Decision  `json:",omitempty"`
	Scope                                                                                            *agent.Scope     `json:",omitempty"`
	Check                                                                                            *workspace.Check `json:",omitempty"`
}
type Response struct {
	Proof                                                                       *agent.TurnProof `json:",omitempty"`
	Protocol, RequestDigest                                                     string
	Expires                                                                     int64
	Authorized, ModelTransport, AccountAuthorized, WorkerIsolated, CheckerReady bool
}
type conn struct {
	*net.UnixConn
	reader *bufio.Reader
}

func (c *conn) Read(p []byte) (int, error) { return c.reader.Read(p) }

// SamePeer enforces the service UID on both ends of the worker socket.
func SamePeer(c *net.UnixConn) bool {
	raw, e := c.SyscallConn()
	if e != nil {
		return false
	}
	same := false
	e = raw.Control(func(fd uintptr) {
		u, e := syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
		same = e == nil && u.Uid == uint32(os.Geteuid()) && u.Pid > 0
	})
	return e == nil && same
}
func (p Profile) exchange(ctx context.Context, r Request) (Response, io.ReadWriteCloser, error) {
	var v Response
	if !p.valid() || !owned(filepath.Dir(p.Socket), os.ModeDir) || !owned(p.Socket, os.ModeSocket) {
		return v, nil, ErrSupervisor
	}
	r.Issued = time.Now().Unix()
	r.Protocol, r.Nonce, r.Project, r.Account, r.Model, r.Effort = Protocol, rand.Text(), p.Project, p.Account, p.Model, p.Effort
	r.WorkerDigest, r.CheckerDigest, r.Toolchain = p.WorkerDigest, p.CheckerDigest, p.Toolchain
	data, e := json.Marshal(r)
	if e != nil || len(data) > 16384 || domain.Sensitive(data) {
		return v, nil, domain.ErrDenied
	}
	d := net.Dialer{Timeout: 3 * time.Second}
	link, e := d.DialContext(ctx, "unix", p.Socket)
	if e != nil {
		return v, nil, ErrSupervisor
	}
	keep := false
	defer func() {
		if !keep {
			link.Close()
		}
	}()
	unix, ok := link.(*net.UnixConn)
	if !ok || !SamePeer(unix) {
		return v, nil, ErrSupervisor
	}
	end := time.Now().Add(5 * time.Second)
	if t, ok := ctx.Deadline(); ok && t.Before(end) {
		end = t
	}
	if link.SetDeadline(end) != nil {
		return v, nil, ErrSupervisor
	}
	if _, e = io.Copy(link, bytes.NewReader(append(data, '\n'))); e != nil {
		return v, nil, ErrSupervisor
	}
	reader := bufio.NewReaderSize(link, 8192)
	line, e := reader.ReadSlice('\n')
	if e != nil || domain.Strict(line, &v) != nil || v.Protocol != Protocol || v.RequestDigest != domain.Hash(data) || v.Expires <= time.Now().Unix() || v.Expires > time.Now().Unix()+60 {
		return Response{}, nil, ErrSupervisor
	}
	if e = ctx.Err(); e != nil {
		return Response{}, nil, e
	}
	if !v.Authorized {
		return v, nil, domain.ErrDenied
	}
	if r.Action != "open" && r.Action != "preflight" {
		return v, nil, nil
	}
	if !v.WorkerIsolated || !v.ModelTransport || !v.AccountAuthorized || !v.CheckerReady || reader.Buffered() != 0 {
		return v, nil, domain.ErrDenied
	}
	if link.SetDeadline(time.Time{}) != nil {
		return v, nil, ErrSupervisor
	}
	keep = true
	return v, &conn{unix, reader}, nil
}

func (p Profile) Check(ctx context.Context, profile store.Profile, item domain.Item, account string) error {
	if account != p.Account || profile.Project != p.Project || item.Project != p.Project || !domain.Digest(profile.Policy) || item.Validate() != nil {
		return domain.ErrDenied
	}
	v, _, e := p.exchange(ctx, Request{Action: "admit", Ticket: domain.Key(item), Policy: profile.Policy})
	if e != nil {
		return e
	}
	if !v.WorkerIsolated {
		return workspace.ErrIsolation
	}
	if !v.ModelTransport || !v.AccountAuthorized {
		return ErrModel
	}
	if !v.CheckerReady {
		return ErrChecker
	}
	return nil
}
func (p Profile) Confirm(ctx context.Context, d store.Decision, profile store.Profile) error {
	if d.Changes != "" && (d.Allow || !domain.Digest(d.Changes)) || profile.Project != p.Project || !domain.Digest(profile.Policy) || !domain.Digest(d.Subject) || !domain.Digest(d.Run) || !domain.ID(d.Actor) || !domain.ID(d.Delivery) {
		return domain.ErrDenied
	}
	_, _, e := p.exchange(ctx, Request{Action: "decide", Policy: profile.Policy, Decision: &d})
	return e
}
func (p Profile) Open(ctx context.Context, s agent.Scope, c *workspace.Checkout) (io.ReadWriteCloser, error) {
	if c == nil || !c.Matches(s) || !s.Valid() || s.Account != p.Account || s.Model != p.Model || s.Effort != p.Effort || s.Workspace != domain.Key(s.Run, s.Role, s.Epoch) || (s.Role != "spec" && s.Role != "implement") {
		return nil, domain.ErrDenied
	}
	_, link, e := p.exchange(ctx, Request{Action: "open", Policy: s.Policy, Scope: &s})
	return link, e
}
func (p Profile) Seal(ctx context.Context, s agent.Scope) (agent.TurnProof, error) {
	if !s.Valid() || s.Account != p.Account || s.Model != p.Model || s.Effort != p.Effort || s.Workspace != domain.Key(s.Run, s.Role, s.Epoch) {
		return agent.TurnProof{}, domain.ErrDenied
	}
	v, _, e := p.exchange(ctx, Request{Action: "seal", Policy: s.Policy, Scope: &s})
	if e != nil {
		return agent.TurnProof{}, e
	}
	if v.Proof == nil || v.Proof.Scope != domain.Key(s) {
		return agent.TurnProof{}, domain.ErrUnknown
	}
	return *v.Proof, nil
}
func (p Profile) authorizeCheck(ctx context.Context, c workspace.Check, image string) error {
	if image != p.CheckerDigest || !domain.Digest(c.Policy) || !domain.Digest(c.Run) || c.Epoch < 1 {
		return domain.ErrDenied
	}
	v, _, e := p.exchange(ctx, Request{Action: "check", Policy: c.Policy, Check: &c})
	if e != nil {
		return e
	}
	if !v.CheckerReady {
		return ErrChecker
	}
	return nil
}
func (p Profile) config() codexpilot.Config {
	return codexpilot.Config{WorkDir: p.WorkDir, Model: p.Model, Effort: p.Effort, Account: p.Account, WorkerDigest: p.WorkerDigest, Authority: p, Checker: workspace.Checker{RootFS: p.CheckerRoot, WorkDir: p.WorkDir, Toolchain: p.Toolchain, ImageDigest: p.CheckerDigest, Authorize: p.authorizeCheck}}
}
