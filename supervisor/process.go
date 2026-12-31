//go:build linux

package supervisor

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/workspace"
)

func immutable(f *os.File, dir bool) bool {
	var fs syscall.Statfs_t
	st, e := f.Stat()
	return e == nil && st.Sys().(*syscall.Stat_t).Uid == 0 && st.Mode()&(0022|os.ModeSetuid|os.ModeSetgid) == 0 &&
		((dir && st.IsDir()) || (!dir && st.Mode().IsRegular() && st.Mode()&0111 != 0)) &&
		syscall.Fstatfs(int(f.Fd()), &fs) == nil && fs.Flags&1 != 0 // ST_RDONLY
}

func pinnedLauncher(cfg Settings) (*os.File, error) {
	actual, e := filepath.EvalSymlinks(cfg.Launcher)
	if e != nil || !filepath.IsAbs(cfg.Launcher) || actual != cfg.Launcher {
		return nil, domain.ErrDenied
	}
	f, e := os.OpenFile(actual, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if e != nil {
		return nil, domain.ErrDenied
	}
	var magic [4]byte
	if !immutable(f, false) {
		f.Close()
		return nil, domain.ErrDenied
	}
	if _, e = f.ReadAt(magic[:], 0); e != nil || string(magic[:]) != "\x7fELF" {
		f.Close()
		return nil, domain.ErrDenied
	}
	h := sha256.New()
	n, e := io.Copy(h, io.LimitReader(f, (256<<20)+1))
	if e != nil || n > 256<<20 || "sha256:"+hex.EncodeToString(h.Sum(nil)) != cfg.LauncherDigest {
		f.Close()
		return nil, domain.ErrDenied
	}
	return f, nil
}

// The authority also attests the actual mounted image digest. Checking only
// the presence of executable names would not establish that identity.
func checkerReady(root string) bool {
	for i, name := range []string{root, filepath.Join(root, "usr/local/go/bin/go"), filepath.Join(root, "usr/bin/prlimit")} {
		real, e := filepath.EvalSymlinks(name)
		if e != nil || name != real {
			return false
		}
		f, e := os.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
		if e != nil {
			return false
		}
		ok := immutable(f, i == 0)
		f.Close()
		if !ok {
			return false
		}
	}
	return true
}

func delegated(dir string) bool {
	var stat syscall.Statfs_t
	real, e := filepath.EvalSymlinks(dir)
	if e != nil || real != dir || !strings.HasPrefix(real, "/sys/fs/cgroup/") || syscall.Statfs(dir, &stat) != nil || stat.Type != 0x63677270 {
		return false
	}
	st, e := os.Stat(dir)
	return e == nil && st.IsDir() && st.Mode().Perm()&0022 == 0 && st.Sys().(*syscall.Stat_t).Uid == uint32(os.Geteuid())
}

// An operator delegates a cgroup v2 subtree. There is no process-group-only
// fallback. Children enter the bounded group before executing any instruction.
func group(root, id string) (*os.File, error) {
	if !domain.Digest(id) || !delegated(root) {
		return nil, workspace.ErrIsolation
	}
	path := filepath.Join(root, "minka-"+id[7:])
	if os.Mkdir(path, 0700) != nil {
		return nil, workspace.ErrIsolation
	}
	for name, value := range map[string]string{"pids.max": "128", "memory.max": "1073741824", "memory.swap.max": "0", "cpu.max": "100000 100000"} {
		if control(path, name, value) != nil {
			os.Remove(path)
			return nil, workspace.ErrIsolation
		}
	}
	f, e := os.OpenFile(path, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0)
	if e != nil {
		os.Remove(path)
		return nil, workspace.ErrIsolation
	}
	return f, nil
}

func control(group, name, value string) error {
	f, e := os.OpenFile(filepath.Join(group, name), os.O_WRONLY|syscall.O_NOFOLLOW, 0)
	if e != nil {
		return e
	}
	defer f.Close()
	_, e = io.WriteString(f, value)
	return e
}

// Launch is the entire fd 4 contract for a pinned site launcher. FD 5 is
// the only checkout handle. Preflight has no checkout and cannot enter a turn.
type Launch struct {
	Challenge Challenge
	Deadline  int64
	Access    string
}

type process struct {
	io.ReadCloser
	io.WriteCloser
	cmd    *exec.Cmd
	group  *os.File
	once   sync.Once
	done   func() error
	cancel context.CancelFunc
	result error
}

func (o *Operator) Start(ctx context.Context, r Request) (io.ReadWriteCloser, error) {
	until, allowed := o.consume(r)
	if !allowed || (r.Action != "open" && r.Action != "preflight") || !validAction(r) || ctx.Err() != nil || !immutable(o.launcher, false) {
		return nil, domain.ErrDenied
	}
	if when, ok := ctx.Deadline(); ok && when.Before(until) {
		until = when
	}
	launch := Launch{o.challenge(r), until.Unix(), "none"}
	input, output, e := os.Pipe()
	if e != nil {
		return nil, workspace.ErrIsolation
	}
	defer input.Close()
	defer output.Close()
	files := []*os.File{o.launcher, input}
	if v := r.Scope; v != nil {
		path := filepath.Join(o.profile.WorkDir, v.Workspace[7:])
		if !private(path, os.ModeDir) {
			return nil, domain.ErrDenied
		}
		checkout, e := os.OpenFile(path, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0)
		if e != nil {
			return nil, domain.ErrDenied
		}
		defer checkout.Close()
		files = append(files, checkout)
		launch.Access = "read-only"
		if v.Role == "implement" {
			launch.Access = "workspace-write"
		}
	}
	b, e := json.Marshal(launch)
	if e != nil || len(b) > 4095 {
		return nil, domain.ErrDenied
	}
	if _, e = output.Write(append(b, '\n')); e != nil {
		return nil, domain.ErrDenied
	}
	output.Close()
	cg, e := group(o.cfg.CgroupRoot, channelID(r))
	if e != nil {
		return nil, e
	}
	started := false
	defer func() {
		if !started {
			cg.Close()
			os.Remove(cg.Name())
		}
	}()
	live, cancel := context.WithDeadline(ctx, until)
	cmd := exec.CommandContext(live, "/proc/self/fd/3", "app-server")
	cmd.Dir = "/"
	cmd.Env = []string{}
	cmd.ExtraFiles = files
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL, UseCgroupFD: true, CgroupFD: int(cg.Fd())}
	out, e := cmd.StdoutPipe()
	if e != nil {
		cancel()
		return nil, workspace.ErrIsolation
	}
	in, e := cmd.StdinPipe()
	if e != nil {
		cancel()
		out.Close()
		return nil, workspace.ErrIsolation
	}
	if e = cmd.Start(); e != nil {
		cancel()
		in.Close()
		out.Close()
		return nil, workspace.ErrIsolation
	}
	started = true
	p := &process{ReadCloser: out, WriteCloser: in, cmd: cmd, group: cg, cancel: cancel, done: func() error { return o.stopped(r) }}
	context.AfterFunc(live, func() { p.Close() })
	return p, nil
}

func (p *process) Close() error {
	p.once.Do(func() {
		p.result = domain.ErrUnknown
		p.cancel()
		p.WriteCloser.Close()
		p.ReadCloser.Close()
		defer p.group.Close()
		// Keep the handle open to defeat replacement of the cgroup pathname.
		target := "/proc/self/fd/" + strconv.Itoa(int(p.group.Fd()))
		killed := control(target, "cgroup.kill", "1") == nil
		reaped := make(chan struct{})
		go func() { _ = p.cmd.Wait(); close(reaped) }()
		timeout := time.NewTimer(2 * time.Second)
		defer timeout.Stop()
		select {
		case <-timeout.C:
			return
		case <-reaped:
		}
		if !killed {
			return
		}
		ticker := time.NewTicker(20 * time.Millisecond)
		defer ticker.Stop()
		for {
			data, e := os.ReadFile(filepath.Join(target, "cgroup.events"))
			if e != nil {
				return
			}
			if bytes.Contains(append([]byte{'\n'}, data...), []byte("\npopulated 0\n")) {
				current, e := os.Lstat(p.group.Name())
				held, e2 := p.group.Stat()
				if e == nil && e2 == nil && os.SameFile(current, held) && os.Remove(p.group.Name()) == nil {
					p.result = p.done()
				}
				return
			}
			select {
			case <-timeout.C:
				return
			case <-ticker.C:
			}
		}
	})
	return p.result
}
