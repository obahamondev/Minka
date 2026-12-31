package localrun

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	"github.com/obahamondev/Minka/internal/console"
	"github.com/obahamondev/Minka/internal/domain"
)

// Set at packaging after building the native, nonpersistent WebKit shell.
var ShellHash string

type handoff struct {
	Origin   string `json:"origin"`
	Leaf     string `json:"leaf"`
	Creator  string `json:"creator"`
	Reviewer string `json:"reviewer"`
}

func revision() (string, error) {
	var sha string
	clean := false
	if info, present := debug.ReadBuildInfo(); present {
		for _, s := range info.Settings {
			switch s.Key {
			case "vcs.revision":
				sha = s.Value
			case "vcs.modified":
				clean = s.Value == "false"
			}
		}
	}
	if !domain.SHA(sha) || !clean {
		return "", errors.New("local review requires a clean, revision-stamped Minka binary")
	}
	return sha, nil
}

// A private browser harness may consume the bootstrap once. No launch
// capability is printed or placed in a process argument or URL.
func publish(path string, data []byte) (func(), error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil, domain.ErrInvalid
	}
	dir := filepath.Dir(path)
	st, err := os.Lstat(dir)
	if err != nil || !isPrivate(st, true) {
		return nil, domain.ErrDenied
	}
	f, err := os.CreateTemp(dir, ".launch-")
	if err != nil {
		return nil, err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err != nil {
		f.Close()
		return nil, err
	}
	st, err = f.Stat()
	closeErr := f.Close()
	if closeErr != nil || err != nil {
		return nil, domain.ErrDenied
	}
	if err = os.Link(f.Name(), path); err != nil {
		return nil, err
	}
	clearFile := func() {
		if actual, e := os.Lstat(path); e == nil && os.SameFile(st, actual) {
			_ = os.Remove(path)
		}
	}
	return clearFile, nil
}

func desk(ctx context.Context, data []byte, smoke bool, output io.Writer) (*exec.Cmd, error) {
	if runtime.GOOS != "darwin" || !domain.Digest(ShellHash) {
		return nil, errors.New("use the packaged Mac launcher or specify a new private -handoff file")
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	path := filepath.Join(filepath.Dir(exe), "MinkaDesk")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 16<<20 || info.Mode().Perm()&0022 != 0 {
		return nil, domain.ErrDenied
	}
	raw, err := os.ReadFile(path)
	if err != nil || domain.Hash(raw) != ShellHash {
		return nil, domain.ErrCorrupt
	}
	cmd := exec.CommandContext(ctx, path)
	if smoke {
		cmd.Args = append(cmd.Args, "--presentation-check")
	}
	cmd.Stdin = bytes.NewReader(data)
	cmd.Stdout = output
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	for _, key := range []string{"HOME", "TMPDIR", "LANG", "USER", "LOGNAME", "__CF_USER_TEXT_ENCODING"} {
		if v := os.Getenv(key); v != "" {
			cmd.Env = append(cmd.Env, key+"="+v)
		}
	}
	return cmd, cmd.Start()
}

// Serve owns one isolated installation for the life of the parent command.
// It never dispatches an external worker or reads a login profile.
func Serve(ctx context.Context, root, file string, smoke bool, w io.Writer) error {
	if root == "" || file != "" && smoke {
		return domain.ErrInvalid
	}
	priv, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	sha, err := revision()
	if err != nil {
		return err
	}
	assets, err := console.LocalAssets(sha)
	if err != nil {
		return errors.New("the embedded Nuxt build must match this exact clean revision")
	}
	if smoke {
		info, err := os.Lstat(priv)
		if err != nil || !isPrivate(info, true) {
			return domain.ErrDenied
		}
		entries, err := os.ReadDir(priv)
		if err != nil || len(entries) != 0 {
			return errors.New("presentation check requires a new, empty private directory")
		}
	}
	e, err := openEngine(ctx, priv, sha)
	if err != nil {
		return fmt.Errorf("check the private state directory, the matching %s compiler and native Git: %w", runtime.Version(), err)
	}
	defer e.close()
	pair, err := console.EphemeralLoopbackTLS()
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer listener.Close()
	addr := listener.Addr().String()
	if !loopback(addr) {
		return domain.ErrDenied
	}
	h := handoff{"https://" + addr, base64.StdEncoding.EncodeToString(pair.Certificate[0]), nonce(), nonce()}
	data, err := json.Marshal(h)
	if err != nil {
		return err
	}
	defer clear(data)
	api := newWeb(e, assets, addr, h.Creator, h.Reviewer)
	run, stop := context.WithCancel(ctx)
	defer stop()
	srv := &http.Server{Handler: api, ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 45 * time.Second, MaxHeaderBytes: 16 << 10,
		TLSConfig: &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS13}, ErrorLog: log.New(io.Discard, "", 0), BaseContext: func(net.Listener) context.Context { return run }}
	done := make(chan error, 1)
	defer func() {
		stop()
		timeout, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		if srv.Shutdown(timeout) != nil {
			srv.Close()
		}
	}()
	exited := make(chan error, 1)
	var diagnostic bytes.Buffer
	if file != "" {
		remove, err := publish(file, data)
		if err != nil {
			return err
		}
		defer remove()
		timer := time.AfterFunc(90*time.Second, remove)
		defer timer.Stop()
	} else {
		output := w
		if smoke {
			output = io.MultiWriter(w, &diagnostic)
		}
		child, err := desk(run, data, smoke, output)
		if err != nil {
			return err
		}
		go func() { exited <- child.Wait() }()
	}
	// Recovery marks prior attempts interrupted. Only never-started,
	// explicitly queued approvals are eligible for a first start.
	e.mu.Lock()
	if ctx.Err() == nil {
		e.dispatchLocked()
	}
	e.mu.Unlock()
	go func() { done <- srv.ServeTLS(listener, "", "") }()
	fmt.Fprintf(w, "Minka %s · %s · %s · 127.0.0.1 · Ctrl+C to stop\n", Profile, sha, runtime.Version())
	select {
	case <-ctx.Done():
		if smoke {
			return ctx.Err()
		}
		return nil
	case err := <-done:
		if !smoke && errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case err := <-exited:
		if err != nil && (smoke || ctx.Err() == nil) {
			return fmt.Errorf("native window closed unexpectedly (%s)", strings.TrimSpace(err.Error()))
		}
		if smoke {
			return e.presentationReceipt(ctx, w, diagnostic.String())
		}
		return nil
	}
}
