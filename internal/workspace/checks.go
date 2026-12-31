//go:build linux

package workspace

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/phase"
	"github.com/obahamondev/Minka/internal/pilot"
)

// Check identifies a single approved action. The worker is never given
// a path, tool argument, command, credential or environment from the model.
type Check struct {
	Run, Node, Policy, Input, Head, Source, Tests string
	Epoch                                         int64
}
type Evidence struct {
	Report pilot.Receipt
	Log    []byte
	Binary string
}

// Checker requires an operator-attested read-only toolchain image. Its
// authorization callback must verify the image, resource policy and lease.
// Only a copy of the exact approved inputs is visible inside each namespace.
type Checker struct {
	RootFS, WorkDir, Toolchain, ImageDigest string
	Authorize                               func(context.Context, Check, string) error
}

func (c Checker) Validate() error {
	if !filepath.IsAbs(c.RootFS) || filepath.Clean(c.RootFS) != c.RootFS || c.RootFS == "/" || !domain.Digest(c.ImageDigest) || !domain.ID(c.Toolchain) || c.Authorize == nil {
		return domain.ErrDenied
	}
	if info, e := os.Lstat(c.RootFS); e != nil || !info.IsDir() || info.Mode().Perm()&0022 != 0 {
		return domain.ErrDenied
	}
	if info, e := os.Lstat(c.WorkDir); e != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return domain.ErrDenied
	}
	real, e := filepath.EvalSymlinks(c.RootFS)
	if e != nil || real != c.RootFS || c.WorkDir == c.RootFS || strings.HasPrefix(c.WorkDir, c.RootFS+"/") || strings.HasPrefix(c.RootFS, c.WorkDir+"/") {
		return domain.ErrDenied
	}
	fs, e := os.OpenRoot(c.RootFS)
	if e != nil {
		return domain.ErrDenied
	}
	defer fs.Close()
	for _, bin := range []string{"usr/local/go/bin/go", "usr/bin/prlimit"} {
		info, e := fs.Stat(bin)
		if e != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 || info.Mode().Perm()&0022 != 0 {
			return domain.ErrDenied
		}
	}
	return nil
}
func (r Check) command(source, tests []byte) ([]string, error) {
	if !domain.Digest(r.Run) || !domain.Digest(r.Policy) || !domain.Digest(r.Input) || !domain.SHA(r.Head) || r.Epoch < 1 || len(source) == 0 || r.Source != domain.Hash(source) || phase.ValidateDiff(map[string][]byte{"main.go": source}, []string{"main.go"}) != nil {
		return nil, domain.ErrDenied
	}
	switch r.Node {
	case "local_build":
		if r.Tests != "" || len(tests) != 0 {
			return nil, domain.ErrDenied
		}
		return []string{"build", "-trimpath", "-buildvcs=false", "-mod=readonly", "-o", "/out/service", "main.go"}, nil
	case "qa_execute":
		if len(tests) == 0 || len(tests) > 65536 || domain.Hash(tests) != r.Tests {
			return nil, domain.ErrDenied
		}
		return []string{"test", "-json", "-count=1", "-timeout=20s", "-buildvcs=false", "-mod=readonly", "main.go", "acceptance_test.go"}, nil
	}
	return nil, domain.ErrDenied
}

// Matches reconstructs the exact fixed command from the sealed input files.
// Verification performs no execution and needs no credentials or filesystem.
func (r Check) Matches(report pilot.Receipt, image, toolchain string, source, tests, log []byte) bool {
	argv, e := r.command(source, tests)
	return e == nil && domain.Digest(image) && domain.ID(toolchain) && report.Toolchain == toolchain && report.Exit == 0 && report.DurationMS >= 0 && report.SHA == r.Head && report.CommandHash == domain.Key(image, argv, r) && report.LogDigest == domain.Hash(log)
}

type limitedLog struct{ buf bytes.Buffer }

func (b *limitedLog) Bytes() []byte { return b.buf.Bytes() }

func (b *limitedLog) Write(p []byte) (int, error) {
	if len(p) > 1<<20-b.buf.Len() {
		return 0, domain.ErrBudget
	}
	return b.buf.Write(p)
}
func (c Checker) Run(ctx context.Context, r Check, source, tests []byte) (Evidence, error) {
	var proof Evidence
	argv, e := r.command(source, tests)
	if e != nil {
		return proof, e
	}
	if e = c.Validate(); e != nil {
		return proof, e
	}
	if e = Probe(ctx); e != nil {
		return proof, e
	}
	if e = c.Authorize(ctx, r, c.ImageDigest); e != nil {
		return proof, e
	}
	base, e := filepath.Abs(c.WorkDir)
	if e != nil {
		return proof, e
	}
	dir, e := os.MkdirTemp(base, "check-")
	if e != nil {
		return proof, e
	}
	defer os.RemoveAll(dir)
	src := filepath.Join(dir, "src")
	if e = os.Mkdir(src, 0700); e != nil {
		return proof, e
	}
	files := map[string][]byte{"go.mod": []byte(pilot.Module), "main.go": source}
	if r.Node == "qa_execute" {
		files["acceptance_test.go"] = tests
	}
	for name, data := range files {
		if e = os.WriteFile(filepath.Join(src, name), data, 0400); e != nil {
			return proof, e
		}
	}
	args := append(flags(), "--ro-bind", c.RootFS, "/", "--proc", "/proc", "--dev", "/dev", "--size", "536870912", "--tmpfs", "/tmp", "--dir", "/tmp/home", "--ro-bind", src, "/src", "--chdir", "/src")
	out := filepath.Join(dir, "out")
	if r.Node == "local_build" {
		if e = os.Mkdir(out, 0700); e != nil {
			return proof, e
		}
		args = append(args, "--bind", out, "/out")
	}
	for k, v := range map[string]string{"GOPATH": "/tmp/gopath", "GOCACHE": "/tmp/cache", "CGO_ENABLED": "0", "GOWORK": "off", "GOTOOLCHAIN": "local", "GOENV": "off", "GOTELEMETRY": "off", "GOPROXY": "off", "GOMAXPROCS": "2", "GOMEMLIMIT": "384MiB"} {
		args = append(args, "--setenv", k, v)
	}
	args = append(args, "--", "/usr/bin/prlimit", "--cpu=90:90", "--as=2147483648:2147483648", "--nofile=256:256", "--nproc=64:64", "--fsize=67108864:67108864", "--", "/usr/local/go/bin/go")
	args = append(args, argv...)
	ctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bwrap, args...)
	cmd.Env = []string{}
	cmd.WaitDelay = 2 * time.Second
	var log limitedLog
	cmd.Stdout = &log
	cmd.Stderr = &log
	start := time.Now()
	e = cmd.Run()
	proof.Report = pilot.Receipt{SHA: r.Head, CommandHash: domain.Key(c.ImageDigest, argv, r), LogDigest: domain.Hash(log.Bytes()), Toolchain: c.Toolchain, DurationMS: time.Since(start).Milliseconds()}
	if domain.Sensitive(log.Bytes()) {
		return Evidence{}, domain.ErrDenied
	}
	proof.Log = bytes.Clone(log.Bytes())
	if e != nil {
		proof.Report.Exit = -1
		var exit *exec.ExitError
		if errors.As(e, &exit) {
			proof.Report.Exit = exit.ExitCode()
		}
		return proof, e
	}
	if r.Node == "local_build" {
		f, e := os.OpenFile(filepath.Join(out, "service"), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
		if e != nil {
			return proof, domain.ErrCorrupt
		}
		defer f.Close()
		st, e := f.Stat()
		if e != nil || !st.Mode().IsRegular() || st.Size() == 0 || st.Size() > 64<<20 || st.Sys().(*syscall.Stat_t).Nlink != 1 {
			return proof, domain.ErrCorrupt
		}
		data, e := io.ReadAll(io.LimitReader(f, 64<<20+1))
		if e != nil || int64(len(data)) != st.Size() {
			return proof, domain.ErrCorrupt
		}
		proof.Binary = domain.Hash(data)
	}
	return proof, nil
}
