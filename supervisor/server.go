//go:build linux

// Package supervisor provides a fail-closed local endpoint for a dedicated
// worker operator. It owns framing, identity checks and lifetimes. A Backend
// supplies the site's authenticated authority and isolated App Server.
package supervisor

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/obahamondev/Minka/internal/agent"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/store"
	"github.com/obahamondev/Minka/internal/worker"
	"github.com/obahamondev/Minka/internal/workspace"
)

type Request = worker.Request
type Profile = worker.Profile
type Scope = agent.Scope
type Check = workspace.Check
type Decision = store.Decision

// Permit is short-lived and bound to this request. Deadline also limits
// the process lifetime and must stay within its lease. No credential bytes.
type Permit struct {
	Deadline                                                        time.Time
	ModelTransport, AccountAuthorized, WorkerIsolated, CheckerReady bool
}

// Backend is implemented by a trusted installation, never by model code.
// Authorize must check the live lease, scope, grant, quota and image pins.
// It must atomically consume external decisions and fence duplicate launches
// across restarts. Start launches one isolated process for this exact request.
// Its Close must stop all descendants and unblock all I/O. Seal must prove
// that writes have stopped before a checkout can be read by the controller.
type Backend interface {
	Authorize(context.Context, Request) (Permit, error)
	Start(context.Context, Request) (io.ReadWriteCloser, error)
	Seal(context.Context, Request) error
}
type Server struct {
	profile      Profile
	backend      Backend
	listener     *net.UnixListener
	active       chan struct{}
	mu           sync.Mutex
	seen         map[string]int64
	observations map[string]*observation
}

func privateParent(path string) bool {
	dir := filepath.Dir(path)
	actual, e := filepath.EvalSymlinks(dir)
	if e != nil || actual != dir || dir == "/" {
		return false
	}
	st, e := os.Lstat(dir)
	return e == nil && st.IsDir() && st.Mode().Perm() == 0700 && st.Sys().(*syscall.Stat_t).Uid == uint32(os.Geteuid())
}

// Listen creates only a fresh Unix socket in a private, canonical directory.
// An existing socket or file belongs to its current operator and is untouched.
func Listen(profileFile string, b Backend) (*Server, error) {
	p, e := worker.Read(profileFile)
	if e != nil || b == nil || !privateParent(p.Socket) {
		return nil, domain.ErrDenied
	}
	if _, e = os.Lstat(p.Socket); !errors.Is(e, os.ErrNotExist) {
		return nil, domain.ErrConflict
	}
	l, e := net.ListenUnix("unix", &net.UnixAddr{Name: p.Socket, Net: "unix"})
	if e != nil {
		return nil, e
	}
	l.SetUnlinkOnClose(true)
	if e = os.Chmod(p.Socket, 0600); e != nil {
		l.Close()
		return nil, e
	}
	return &Server{profile: p, backend: b, listener: l, active: make(chan struct{}, 1), seen: make(map[string]int64)}, nil
}
func (s *Server) Close() error { return s.listener.Close() }

// Serve runs until the caller cancels the context or closes the listener.
// A single model channel and at most eight peers are admitted concurrently.
func (s *Server) Serve(ctx context.Context) error {
	group, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(group, func() { s.Close() })
	var wg sync.WaitGroup
	defer func() { cancel(); stop(); s.Close(); wg.Wait() }()
	capacity := make(chan struct{}, 8)
	for {
		c, e := s.listener.AcceptUnix()
		if e != nil {
			if errors.Is(e, net.ErrClosed) {
				return nil
			}
			return e
		}
		if !worker.SamePeer(c) {
			c.Close()
			continue
		}
		select {
		case capacity <- struct{}{}:
			wg.Go(func() { defer func() { <-capacity }(); s.handle(group, c) })
		default:
			c.Close()
		}
	}
}

func matchesProfile(p Profile, r Request, now int64) bool {
	return r.Protocol == worker.Protocol && len(r.Nonce) >= 20 && domain.ID(r.Nonce) &&
		r.Issued >= now-10 && r.Issued <= now+2 && r.Project == p.Project &&
		r.Model == p.Model && r.Account == p.Account && r.Effort == p.Effort &&
		r.WorkerDigest == p.WorkerDigest && r.CheckerDigest == p.CheckerDigest &&
		r.Toolchain == p.Toolchain && validAction(r)
}

func (s *Server) accept(r Request, now int64) bool {
	if !matchesProfile(s.profile, r, now) {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, expires := range s.seen {
		if expires < now {
			delete(s.seen, k)
		}
	}
	if len(s.seen) >= 1024 || s.seen[r.Nonce] != 0 {
		return false
	}
	s.seen[r.Nonce] = now + 30
	return true
}
func validAction(r Request) bool {
	d, c, v := r.Decision, r.Check, r.Scope
	switch r.Action {
	case "probe", "preflight":
		return r.Policy == "" && r.Ticket == "" && d == nil && v == nil && c == nil
	case "admit":
		return domain.Digest(r.Policy) && domain.Digest(r.Ticket) && d == nil && v == nil && c == nil
	case "decide":
		return domain.Digest(r.Policy) && r.Ticket == "" && d != nil && v == nil && c == nil && domain.Digest(d.Run) && domain.Digest(d.Subject) && domain.ID(d.Actor) && d.Actor != "fixture" && domain.ID(d.Delivery) && (d.Changes == "" || !d.Allow && domain.Digest(d.Changes))
	case "open", "seal":
		return r.Ticket == "" && v != nil && d == nil && c == nil && v.Valid() && v.Policy == r.Policy && v.Account == r.Account && v.Model == r.Model && v.Effort == r.Effort && v.Workspace == domain.Key(v.Run, v.Role, v.Epoch) && (v.Role == "spec" || v.Role == "implement")
	case "check":
		return r.Ticket == "" && v == nil && d == nil && c != nil && domain.Digest(r.Policy) && c.Policy == r.Policy && domain.Digest(c.Run) && domain.Digest(c.Input) && domain.SHA(c.Head) && domain.Digest(c.Source) && c.Epoch > 0 && (c.Node == "local_build" && c.Tests == "" || c.Node == "qa_execute" && domain.Digest(c.Tests))
	}
	return false
}

func (s *Server) handle(ctx context.Context, c net.Conn) {
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	setup, end := context.WithTimeout(ctx, 5*time.Second)
	defer end()
	until, _ := setup.Deadline()
	if c.SetDeadline(until) != nil {
		return
	}
	reader := bufio.NewReaderSize(c, 16385)
	raw, e := reader.ReadSlice('\n')
	if e != nil || reader.Buffered() != 0 {
		return
	}
	raw = bytes.TrimSuffix(raw, []byte{'\n'})
	var r Request
	if domain.Sensitive(raw) || domain.Strict(raw, &r) != nil || !s.accept(r, time.Now().Unix()) {
		return
	}
	stream := r.Action == "open" || r.Action == "preflight"
	if stream {
		select {
		case s.active <- struct{}{}:
			defer func() { <-s.active }()
		default:
			return
		}
	}
	// Do not grant or consume a seal while its process is still winding
	// down, or when there is no independently observed completed turn.
	var proof *agent.TurnProof
	if r.Action == "seal" {
		proof, e = s.sealed(setup, r)
		if e != nil {
			return
		}
	}
	permit, e := s.backend.Authorize(setup, r)
	now := time.Now()
	if e != nil || !permit.Deadline.After(now) || permit.Deadline.After(now.Add(3*time.Minute)) {
		return
	}
	if r.Action == "seal" && s.backend.Seal(setup, r) != nil {
		return
	}
	reply := worker.Response{Proof: proof, Protocol: worker.Protocol, RequestDigest: domain.Hash(raw), Expires: min(permit.Deadline.Unix(), now.Unix()+30), Authorized: true, WorkerIsolated: permit.WorkerIsolated, ModelTransport: permit.ModelTransport, AccountAuthorized: permit.AccountAuthorized, CheckerReady: permit.CheckerReady}
	if !stream {
		_ = json.NewEncoder(c).Encode(reply)
		return
	}
	if !permit.WorkerIsolated || !permit.AccountAuthorized || !permit.ModelTransport || !permit.CheckerReady {
		return
	}
	deadline := permit.Deadline
	if r.Action == "preflight" {
		deadline = minTime(deadline, now.Add(30*time.Second))
	}
	live, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	filter := guard{request: r}
	if r.Action == "open" {
		history, err := s.begin(r, deadline)
		if err != nil {
			return
		}
		defer func() { history.receipt = filter.proof(); close(history.ready) }()
	}
	link, e := s.backend.Start(live, r)
	if e != nil || link == nil {
		if link != nil {
			link.Close()
		}
		return
	}
	var closeBoth = sync.OnceFunc(func() { c.Close(); link.Close() })
	defer closeBoth()
	if setup.Err() != nil || live.Err() != nil || json.NewEncoder(c).Encode(reply) != nil || c.SetDeadline(deadline) != nil {
		return
	}
	var wg sync.WaitGroup
	wg.Go(func() { defer closeBoth(); forward(c, link, filter.client) })
	wg.Go(func() { defer closeBoth(); forward(link, c, filter.server) })
	kill := context.AfterFunc(live, closeBoth)
	defer kill()
	wg.Wait()
}
func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func forward(src io.Reader, dst io.Writer, filter func([]byte) ([]byte, error)) {
	sc := bufio.NewScanner(src)
	sc.Buffer(make([]byte, 4096), 2<<20)
	for sc.Scan() {
		v, e := filter(sc.Bytes())
		if e != nil {
			return
		}
		if _, e = io.Copy(dst, io.MultiReader(bytes.NewReader(v), bytes.NewReader([]byte{'\n'}))); e != nil {
			return
		}
	}
}
