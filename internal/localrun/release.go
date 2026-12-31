package localrun

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
)

// No address comes from a request or a provider. Only the controller binds
// the listener. The child has no configuration or credential environment.
func loopback(addr string) bool {
	host, port, err := net.SplitHostPort(addr)
	n, e := strconv.Atoi(port)
	return err == nil && e == nil && host == "127.0.0.1" && n > 1023 && n <= 65535 && strconv.Itoa(n) == port
}
func closed(addr string) bool {
	if !loopback(addr) {
		return false
	}
	c, err := net.DialTimeout("tcp4", addr, 400*time.Millisecond)
	if err == nil {
		c.Close()
		return false
	}
	return errors.Is(err, syscall.ECONNREFUSED)
}

// Called with e.mu held or before the journal is exposed to clients.
func (e *engine) confirmClosed(t Ticket, action, problem string) error {
	t.Problem = problem
	if t.Launch.Address == "" {
		t.Problem = "launch_stopped"
		if problem != "" {
			t.Problem = problem
		}
		return e.recordLocked(&t, action, failed)
	}
	t.Launch.Closed = closed(t.Launch.Address)
	if !t.Launch.Closed {
		t.Problem = "check_closure"
		return e.recordLocked(&t, "port_unconfirmed", uncertain)
	}
	return e.recordLocked(&t, action, stopped)
}

func health(ctx context.Context, t Ticket) ([]Check, error) {
	if !loopback(t.Launch.Address) || len(t.Doc.Checks) != 3 {
		return nil, domain.ErrInvalid
	}
	client := http.Client{Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true, MaxResponseHeaderBytes: 4096}, Timeout: 3 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	out := []Check{}
	for _, ac := range t.Doc.Checks {
		method, path, _ := strings.Cut(ac.Request, " ")
		before := time.Now()
		req, err := http.NewRequestWithContext(ctx, method, "http://"+t.Launch.Address+path, nil)
		if err != nil {
			return nil, err
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		b, readErr := io.ReadAll(io.LimitReader(resp.Body, 2049))
		resp.Body.Close()
		if readErr != nil || len(b) > 2048 || resp.StatusCode != ac.Code {
			return nil, domain.ErrCorrupt
		}
		if ac.Code == 200 {
			var v map[string]string
			if resp.Header.Get("Content-Type") != "application/json" || resp.Header.Get("Cache-Control") != "no-store" || json.Unmarshal(b, &v) != nil || len(v) != 1 || v["status"] != ac.Status {
				return nil, domain.ErrCorrupt
			}
		}
		if ac.Code == 405 && resp.Header.Get("Allow") != "GET" {
			return nil, domain.ErrCorrupt
		}
		out = append(out, Check{ac.Request, resp.StatusCode, domain.Hash(b), time.Since(before).Milliseconds()})
	}
	return out, nil
}

// The binding is durable before exec. If Minka disappears, the only writer
// to the lifetime pipe closes. The service also owns a hard three-minute timer.
func (e *engine) runChild(ctx context.Context, t *Ticket, bin []byte) (string, string) {
	if domain.Hash(bin) != t.Binary || ctx.Err() != nil {
		return "launch_refused", "integrity"
	}
	home, err := os.MkdirTemp(e.work, "service-")
	if err != nil {
		return "launch_refused", "temporary_directory"
	}
	defer os.RemoveAll(home)
	exe := filepath.Join(home, "service")
	if err = os.WriteFile(exe, bin, 0700); err != nil {
		return "launch_refused", "executable"
	}
	ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		return "launch_refused", "bind"
	}
	defer ln.Close()
	addr := ln.Addr().String()
	if !loopback(addr) {
		return "launch_refused", "bind"
	}
	sock, err := ln.File()
	if err != nil {
		return "launch_refused", "socket"
	}
	defer sock.Close()
	read, write, err := os.Pipe()
	if err != nil {
		return "launch_refused", "lifetime"
	}
	defer read.Close()
	defer write.Close()
	until := time.Now().Add(releaseTTL)
	t.Launch = Launch{Address: addr, Deadline: until.UnixMilli()}
	if err = e.step(ctx, t, "socket_bound", probing); err != nil {
		return "launch_stopped", ""
	}
	cmd := exec.Command(exe)
	cmd.Env = []string{}
	cmd.Dir = home
	cmd.ExtraFiles = []*os.File{sock, read}
	// Cancellation and admission cannot cross each other between the final
	// transaction check and the start of this process.
	e.mu.Lock()
	head, _, err := e.j.head(e.j.db, t.ID)
	if err != nil || head.subject() != t.subject() || ctx.Err() != nil || time.Now().UnixMilli() >= t.Release.Expires {
		e.mu.Unlock()
		return "launch_stopped", "stale"
	}
	err = cmd.Start()
	e.mu.Unlock()
	if err != nil {
		return "launch_refused", "executable"
	}
	read.Close()
	sock.Close()
	ln.Close()
	waited := make(chan struct{})
	go func() { _ = cmd.Wait(); close(waited) }()
	defer func() {
		write.Close()
		select {
		case <-waited:
		case <-time.After(1500 * time.Millisecond):
			_ = cmd.Process.Kill()
			<-waited
		}
	}()
	checks, err := health(ctx, *t)
	if ctx.Err() != nil {
		return "service_stopped", ""
	}
	if err != nil {
		return "health_rejected", "health"
	}
	t.Launch.Checks = checks
	if err = e.step(ctx, t, "health_passed", live); err != nil {
		return "service_stopped", ""
	}
	timer := time.NewTimer(time.Until(until))
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return "service_stopped", ""
	case <-timer.C:
		return "lease_ended", ""
	case <-waited:
		if time.Until(until) < time.Second {
			return "lease_ended", ""
		}
		return "child_exited", "unexpected_exit"
	}
}

func (e *engine) releaseBytes(ctx context.Context, t Ticket) ([]byte, error) {
	if t.Profile != e.j.profile || t.Stage != starting {
		return nil, domain.ErrStale
	}
	c, err := e.j.begin(ctx, t.ID, time.Now().UnixMilli())
	if err != nil {
		return nil, err
	}
	defer c.tx.Rollback()
	if c.current.subject() != t.subject() || t.Expires <= c.now {
		return nil, domain.ErrStale
	}
	if err = e.j.decision(c.tx, t, t.Release, staged); err != nil {
		return nil, err
	}
	if err = c.validArchive(t); err != nil {
		return nil, err
	}
	if err = c.verifyRelease(t); err != nil {
		return nil, err
	}
	c.tx.Rollback()
	r, err := t.verifyReview()
	if err != nil {
		return nil, err
	}
	// Never execute bytes supplied by a caller or persisted in the journal.
	// Rebuild from the same pinned template and demand byte-for-byte identity.
	receipt, bin, err := e.build(ctx, t, r)
	if err != nil || !validReceipt(t, &receipt, 0) || receipt.CommandHash != t.Build.CommandHash || domain.Hash(bin) != t.Binary {
		return nil, domain.ErrCorrupt
	}
	return bin, nil
}
func (e *engine) launch(ctx context.Context, t Ticket) {
	prep, cancel := context.WithTimeout(ctx, workTTL)
	bin, err := e.releaseBytes(prep, t)
	cancel()
	action, problem := "launch_refused", "rebuild"
	if err == nil {
		action, problem = e.runChild(ctx, &t, bin)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	head, _, e1 := e.j.head(e.j.db, t.ID)
	if e1 != nil || head.Revision != t.Revision || head.Package != t.Package || !active(head.Stage) {
		return
	}
	if head.Stage == stopping {
		action, problem = "rollback_checked", ""
	}
	_ = e.confirmClosed(head, action, problem)
}
