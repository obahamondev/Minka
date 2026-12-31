//go:build linux

package worker

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/workspace"
)

func TestSeparateRequirements(t *testing.T) {
	complete := Response{Authorized: true, ModelTransport: true, AccountAuthorized: true, WorkerIsolated: true, CheckerReady: true}
	for _, tc := range []struct {
		name    string
		os      error
		setup   func(*Response)
		checker bool
		want    error
	}{
		{"eligible", nil, func(*Response) {}, true, nil},
		{"no_model", nil, func(v *Response) { v.ModelTransport = false }, true, ErrModel},
		{"no_grant", nil, func(v *Response) { v.AccountAuthorized = false }, true, ErrModel},
		{"no_os", workspace.ErrIsolation, func(*Response) {}, true, workspace.ErrIsolation},
		{"no_checker", nil, func(*Response) {}, false, ErrChecker},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := complete
			tc.setup(&v)
			r, e := (Readiness{Supervisor: "ok"}).assess(tc.os, v, tc.checker)
			if !errors.Is(e, tc.want) || r.Ready != (tc.want == nil) {
				t.Fatal(r, e)
			}
		})
	}
}
func TestLocalSupervisor(t *testing.T) {
	dir := t.TempDir()
	if e := os.Chmod(dir, 0700); e != nil {
		t.Fatal(e)
	}
	p := Profile{Project: "demo", Socket: filepath.Join(dir, "worker.sock"), WorkDir: filepath.Join(dir, "workspace"), Model: "example", Effort: "medium", Account: "trial", WorkerDigest: domain.Key("image"), CheckerRoot: filepath.Join(dir, "go"), CheckerDigest: domain.Key("tools"), Toolchain: "go1.26.12"}
	for _, socket := range []string{filepath.Join(p.CheckerRoot, "socket"), filepath.Join(p.WorkDir, "socket")} {
		other := p
		other.Socket = socket
		if other.valid() {
			t.Fatal("authority exposed to worker")
		}
	}
	path := filepath.Join(dir, "worker.json")
	raw, _ := json.Marshal(p)
	if e := os.WriteFile(path, raw, 0600); e != nil {
		t.Fatal(e)
	}
	if q, e := Read(path); e != nil || q != p {
		t.Fatal(e)
	}
	if e := os.Chmod(path, 0644); e != nil {
		t.Fatal(e)
	}
	if _, e := Read(path); !errors.Is(e, domain.ErrDenied) {
		t.Fatal("insecure profile", e)
	}
	srv, e := net.ListenUnix("unix", &net.UnixAddr{Name: p.Socket, Net: "unix"})
	if errors.Is(e, syscall.EPERM) && os.Getenv("GITHUB_ACTIONS") != "true" {
		t.Skip("this host denies Unix sockets; mandatory on the hosted development runner")
	}
	if e != nil {
		t.Fatal(e)
	}
	defer srv.Close()
	if e = os.Chmod(p.Socket, 0600); e != nil {
		t.Fatal(e)
	}
	srv.SetDeadline(time.Now().Add(3 * time.Second))
	result := make(chan error, 1)
	go func() {
		var prev string
		for i := 0; i < 2; i++ {
			c, e := srv.Accept()
			if e != nil {
				result <- e
				return
			}
			c.SetDeadline(time.Now().Add(2 * time.Second))
			line, e := bufio.NewReader(c).ReadBytes('\n')
			var req Request
			if e != nil || domain.Strict(line, &req) != nil || req.Action != "probe" || req.Ticket != "" || req.Scope != nil || req.Nonce == "" {
				c.Close()
				result <- domain.ErrInvalid
				return
			}
			key := domain.Hash(line[:len(line)-1])
			if i == 1 {
				key = prev
			}
			prev = key
			e = json.NewEncoder(c).Encode(Response{Protocol: Protocol, RequestDigest: key, Expires: time.Now().Unix() + 10, Authorized: true, ModelTransport: false})
			c.Close()
			if e != nil {
				result <- e
				return
			}
		}
		result <- nil
	}()
	ctx, stop := context.WithTimeout(t.Context(), 4*time.Second)
	defer stop()
	r, link, e := p.exchange(ctx, Request{Action: "probe"})
	if e != nil || link != nil || r.ModelTransport {
		t.Fatal(e)
	}
	if _, _, e = p.exchange(ctx, Request{Action: "probe"}); !errors.Is(e, ErrSupervisor) {
		t.Fatal("replayed authority", e)
	}
	if e = <-result; e != nil {
		t.Fatal(e)
	}
}
