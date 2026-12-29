//go:build linux

// Package workspace owns private, scoped checkouts. The sandbox launcher
// never accepts a command, mount or credential from model output.
package workspace

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/obahamondev/Minka/internal/agent"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/phase"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

var ErrIsolation = errors.New("isolated worker unavailable")

const bwrap = "/usr/bin/bwrap"

func flags() []string {
	return []string{"--unshare-all", "--new-session", "--die-with-parent", "--clearenv", "--cap-drop", "ALL", "--setenv", "HOME", "/tmp/home", "--setenv", "PATH", "/usr/bin:/bin", "--setenv", "CODEX_HOME", "/tmp/codex"}
}

// Probe exercises actual namespace creation without launching a provider.
// A successful result is necessary, never sufficient for a live deployment.
func Probe(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	args := append(flags(), "--ro-bind", "/usr", "/usr", "--symlink", "usr/lib", "/lib", "--symlink", "usr/lib64", "/lib64", "--tmpfs", "/tmp", "--proc", "/proc", "--dev", "/dev", "--", "/usr/bin/true")
	c := exec.CommandContext(ctx, bwrap, args...)
	c.Env = []string{}
	if output, e := c.CombinedOutput(); e != nil {
		// Only fixed reason codes reach operator logs.
		switch {
		case errors.Is(e, os.ErrNotExist):
			return fmt.Errorf("%w: bubblewrap missing", ErrIsolation)
		case ctx.Err() != nil:
			return fmt.Errorf("%w: probe deadline", ErrIsolation)
		case bytes.Contains(output, []byte("NETLINK_ROUTE")) && bytes.Contains(output, []byte("Operation not permitted")):
			return fmt.Errorf("%w: network namespace, NETLINK_ROUTE denied", ErrIsolation)
		default:
			return fmt.Errorf("%w: namespace probe failed", ErrIsolation)
		}
	}
	return nil
}

type Checkout struct {
	dir   string
	scope agent.Scope
	files map[string]string
}

func (c *Checkout) Matches(s agent.Scope) bool { return c != nil && c.scope == s }
func Prepare(parent string, scope agent.Scope, files map[string][]byte, allowed []string) (*Checkout, error) {
	if !scope.Valid() || phase.ValidateDiff(files, allowed) != nil {
		return nil, domain.ErrDenied
	}
	info, e := os.Lstat(parent)
	if e != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return nil, domain.ErrDenied
	}
	var stat syscall.Statfs_t
	if syscall.Statfs(parent, &stat) != nil || uint64(stat.Bsize)*stat.Bavail < 256<<20 {
		return nil, domain.ErrBudget
	}
	var memory syscall.Sysinfo_t
	if syscall.Sysinfo(&memory) != nil || memory.Totalram*uint64(memory.Unit) < 256<<20 {
		return nil, domain.ErrBudget
	}
	abs, e := filepath.Abs(parent)
	if e != nil {
		return nil, e
	}
	if real, err := filepath.EvalSymlinks(abs); err != nil || real != abs || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return nil, domain.ErrDenied
	}
	dir := filepath.Join(abs, domain.Key(scope.Run, scope.Role, scope.Epoch)[7:])
	if e = os.Mkdir(dir, 0700); e != nil {
		return nil, e
	}
	root, e := os.OpenRoot(dir)
	if e != nil {
		return nil, e
	}
	defer root.Close()
	c := &Checkout{dir, scope, map[string]string{}}
	for name, data := range files {
		if e = root.MkdirAll(filepath.Dir(name), 0700); e != nil {
			return nil, e
		}
		if e = root.WriteFile(name, data, 0600); e != nil {
			return nil, e
		}
		c.files[name] = domain.Hash(data)
	}
	return c, nil
}
func (c *Checkout) Changes(allowed []string) (map[string][]byte, error) {
	out := map[string][]byte{}
	seen := map[string]bool{}
	paths := slices.Clone(allowed)
	for name := range c.files {
		paths = append(paths, name)
	}
	var count int
	var size int64
	e := filepath.WalkDir(c.dir, func(path string, d os.DirEntry, e error) error {
		if e != nil {
			return e
		}
		count++
		if count > 512 {
			return domain.ErrBudget
		}
		name, e := filepath.Rel(c.dir, path)
		if e != nil {
			return domain.ErrDenied
		}
		if d.IsDir() {
			if name != "." && !slices.ContainsFunc(paths, func(f string) bool { return strings.HasPrefix(f, name+"/") }) {
				return domain.ErrDenied
			}
			return nil
		}
		if !slices.Contains(paths, name) {
			return domain.ErrDenied
		}
		if !d.Type().IsRegular() || !phase.SafePath(name) {
			return domain.ErrDenied
		}
		st, e := d.Info()
		if e != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0111 != 0 || st.Size() > 1<<20 || st.Sys().(*syscall.Stat_t).Nlink != 1 {
			return domain.ErrDenied
		}
		size += st.Size()
		if size > 16<<20 {
			return domain.ErrBudget
		}
		data, e := os.ReadFile(path)
		if e != nil {
			return e
		}
		seen[name] = true
		if domain.Hash(data) != c.files[name] {
			out[name] = data
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	for name := range c.files {
		if !seen[name] {
			return nil, domain.ErrDenied
		}
	}
	if c.scope.Role != "implement" && len(out) > 0 {
		return nil, domain.ErrDenied
	}
	if len(out) > 0 {
		if e = phase.ValidateDiff(out, allowed); e != nil {
			return nil, e
		}
	}
	return out, nil
}

// Launcher is an offline worker transport. The trusted, immutable rootfs
// must contain a pinned /usr/bin/codex. No host home or token is inherited.
// This launcher deliberately provides no remote model connectivity.
type Launcher struct {
	RootFS, ExecutableDigest string
	Checkout                 *Checkout
	Authorize                func(context.Context, agent.Scope) error
}

func (l Launcher) Open(ctx context.Context, scope agent.Scope) (io.ReadWriteCloser, error) {
	if l.Authorize == nil || l.Checkout == nil || scope != l.Checkout.scope || !scope.Valid() || !domain.Digest(l.ExecutableDigest) || !filepath.IsAbs(l.RootFS) || filepath.Clean(l.RootFS) != l.RootFS || l.RootFS == "/" {
		return nil, domain.ErrDenied
	}
	if e := l.Authorize(ctx, scope); e != nil {
		return nil, e
	}
	if e := Probe(ctx); e != nil {
		return nil, e
	}
	fs, e := os.OpenRoot(l.RootFS)
	if e != nil {
		return nil, e
	}
	defer fs.Close()
	file, e := fs.Open("usr/bin/codex")
	if e != nil {
		return nil, e
	}
	defer file.Close()
	h := sha256.New()
	if _, e = io.Copy(h, file); e != nil || "sha256:"+hex.EncodeToString(h.Sum(nil)) != l.ExecutableDigest {
		return nil, domain.ErrDenied
	}
	bind := "--ro-bind"
	if scope.Role == "implement" {
		bind = "--bind"
	}
	args := append(flags(), "--ro-bind", l.RootFS, "/", "--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp", "--dir", "/tmp/home", "--dir", "/tmp/codex", bind, l.Checkout.dir, "/work", "--chdir", "/work", "--", "/usr/bin/codex", "app-server")
	cmd := exec.CommandContext(ctx, bwrap, args...)
	cmd.Env = []string{}
	cmd.WaitDelay = 2 * time.Second
	out, e := cmd.StdoutPipe()
	if e != nil {
		return nil, e
	}
	in, e := cmd.StdinPipe()
	if e != nil {
		out.Close()
		return nil, e
	}
	if e = cmd.Start(); e != nil {
		out.Close()
		in.Close()
		return nil, e
	}
	return &process{out, in, cmd}, nil
}

type process struct {
	io.ReadCloser
	io.WriteCloser
	cmd *exec.Cmd
}

func (p *process) Close() error {
	p.WriteCloser.Close()
	p.ReadCloser.Close()
	// Bubblewrap owns the PID namespace. Its teardown also stops descendants.
	_ = p.cmd.Process.Kill()
	return p.cmd.Wait()
}
