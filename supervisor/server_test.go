//go:build linux

package supervisor

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/store"
	"github.com/obahamondev/Minka/internal/worker"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func example() Profile {
	return Profile{Project: "test", Model: "trial", Account: "test-account", Effort: "medium", WorkerDigest: domain.Key("worker"), CheckerDigest: domain.Key("check"), Toolchain: "go1.26.12"}
}
func sample(p Profile) Request {
	return Request{Issued: time.Now().Unix(), Protocol: worker.Protocol, Nonce: rand.Text(), Action: "probe", Project: p.Project, Model: p.Model, Account: p.Account, Effort: p.Effort, WorkerDigest: p.WorkerDigest, CheckerDigest: p.CheckerDigest, Toolchain: p.Toolchain}
}
func TestRequestFence(t *testing.T) {
	p := example()
	s := Server{profile: p, seen: make(map[string]int64)}
	r := sample(p)
	if !s.accept(r, r.Issued) || s.accept(r, r.Issued) {
		t.Fatal("nonce replay")
	}
	r.Nonce = rand.Text()
	if s.accept(r, r.Issued+12) {
		t.Fatal("late request")
	}
	r.Account = "other"
	if s.accept(r, r.Issued) {
		t.Fatal("cross-account")
	}
	r = sample(p)
	r.Action = "open"
	r.Policy = domain.Key("policy")
	v := Scope{Run: domain.Key("run"), Input: domain.Key("input"), Role: "implement", Model: p.Model, Account: p.Account, Policy: r.Policy, Effort: p.Effort, Epoch: 1}
	v.Workspace = domain.Key(v.Run, v.Role, v.Epoch)
	r.Scope = &v
	if !validAction(r) {
		t.Fatal("valid scope")
	}
	v.Epoch++
	if validAction(r) {
		t.Fatal("stale workspace")
	}
	r.Action = "decide"
	r.Scope = nil
	r.Decision = &store.Decision{Run: v.Run, Subject: domain.Key("wait"), Actor: "reviewer", Delivery: "decision1", Changes: domain.Key("changes")}
	if !validAction(r) {
		t.Fatal("changes decision")
	}
	r.Decision.Allow = true
	if validAction(r) {
		t.Fatal("conflicting decision")
	}
}

type probeOnly struct{}

func (probeOnly) Authorize(_ context.Context, r Request) (Permit, error) {
	if r.Action == "probe" {
		return Permit{Deadline: time.Now().Add(20 * time.Second)}, nil
	}
	return Permit{}, domain.ErrDenied
}
func (probeOnly) Start(context.Context, Request) (io.ReadWriteCloser, error) {
	panic("unexpected worker launch")
}
func (probeOnly) Seal(context.Context, Request) error { panic("unexpected worker seal") }
func TestUnixOperator(t *testing.T) {
	p := example()
	dir := t.TempDir()
	if e := os.Chmod(dir, 0700); e != nil {
		t.Fatal(e)
	}
	p.Socket = filepath.Join(dir, "app.sock")
	p.WorkDir = filepath.Join(dir, "work")
	p.CheckerRoot = filepath.Join(dir, "checker")
	path := filepath.Join(dir, "profile.json")
	data, _ := json.Marshal(p)
	if e := os.WriteFile(path, data, 0600); e != nil {
		t.Fatal(e)
	}
	s, e := Listen(path, probeOnly{})
	if errors.Is(e, syscall.EPERM) && os.Getenv("GITHUB_ACTIONS") != "true" {
		t.Skip("Linux sandbox denies Unix sockets")
	}
	if e != nil {
		t.Fatal(e)
	}
	ctx, stop := context.WithTimeout(t.Context(), 6*time.Second)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx) }()
	report, e := worker.Diagnose(ctx, &p)
	if report.Ready || report.Supervisor != "ok" || report.Account != "blocked" || e == nil {
		t.Fatal(report, e)
	}
	if _, e = Listen(path, probeOnly{}); !errors.Is(e, domain.ErrConflict) {
		t.Fatal("socket replaced", e)
	}
	stop()
	if e = <-done; e != nil {
		t.Fatal(e)
	}
}
