//go:build darwin

package portable

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/obahamondev/Minka/internal/agent"
	"github.com/obahamondev/Minka/internal/domain"
)

// A structured-answer channel. The OS enforces the named read-only policy
// even though no command environment is attached to either model turn.
func (n Native) Open(ctx context.Context, expected string, r *Report) (*Channel, error) {
	r.Stage = "official-cli"
	if !filepath.IsAbs(n.CLI) || filepath.Clean(n.CLI) != n.CLI {
		return nil, domain.ErrDenied
	}
	exe, e := filepath.EvalSymlinks(n.CLI)
	if e != nil {
		return nil, domain.ErrDenied
	}
	if n.CLI == DefaultCLI && exe != DefaultCLI {
		return nil, domain.ErrDenied
	}
	f, e := os.Open(exe)
	if e != nil {
		return nil, domain.ErrDenied
	}
	info, st := f.Stat()
	h := sha256.New()
	_, e = io.Copy(h, f)
	f.Close()
	if st != nil || e != nil || !info.Mode().IsRegular() || info.Mode()&0022 != 0 || info.Mode()&0111 == 0 {
		return nil, domain.ErrDenied
	}
	r.CLI = fmt.Sprintf("sha256:%x", h.Sum(nil))
	if (n.CLI != DefaultCLI || n.Pin != "") && r.CLI != n.Pin || expected != "" && r.CLI != expected {
		return nil, domain.ErrStale
	}
	// Never load credentials or pass the parent process's secrets, proxies, API
	// keys, tool sockets or shell startup configuration. Login remains managed
	// by the official app server under the operator's selected CLI profile.
	home, e := os.UserHomeDir()
	if e != nil || !filepath.IsAbs(home) {
		return nil, domain.ErrDenied
	}
	env := []string{"HOME=" + home, "PATH=/usr/bin:/bin:/usr/sbin:/sbin", "LANG=en_US.UTF-8"}
	r.ProfileSource = "default"
	if n.Profile == "" {
		_, r.AmbientExcluded = os.LookupEnv("CODEX_HOME")
	} else {
		r.ProfileSource = "explicit"
		p, e := filepath.EvalSymlinks(n.Profile)
		if e != nil || !filepath.IsAbs(n.Profile) || p != n.Profile {
			return nil, domain.ErrDenied
		}
		env = append(env, "CODEX_HOME="+p)
	}
	d, e := os.MkdirTemp("", "minka42-")
	if e != nil {
		return nil, domain.ErrDenied
	}
	cleanup := true
	defer func() {
		if cleanup {
			os.RemoveAll(d)
		}
	}()
	dir, e := filepath.EvalSymlinks(d)
	if e != nil {
		return nil, domain.ErrDenied
	}
	work := filepath.Join(dir, "checkout")
	if os.Mkdir(work, 0700) != nil || os.WriteFile(filepath.Join(work, "scope"), []byte("PILOT-42"), 0600) != nil ||
		os.WriteFile(filepath.Join(dir, "control"), []byte("canary"), 0600) != nil {
		return nil, domain.ErrDenied
	}
	// Retain the original checkout identity until the entire channel closes.
	pinned, e := os.Open(work)
	if e != nil {
		return nil, domain.ErrDenied
	}
	defer func() {
		if cleanup {
			_ = pinned.Close()
		}
	}()
	env = append(env, "TMPDIR="+dir)
	command := func(c context.Context, args ...string) *exec.Cmd {
		cmd := exec.CommandContext(c, exe, args...)
		cmd.Dir = work
		cmd.Env = env
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.WaitDelay = 2 * time.Second
		cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
		return cmd
	}
	probe, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	r.Stage = "code-signature"
	// Check the signing team as well as the executable's integrity. An
	// alternative path still needs the operator's independent SHA-256 pin.
	const requirement = `-R=anchor apple generic and certificate leaf[subject.OU] = "2DC432GLL2"`
	cs := exec.CommandContext(probe, "/usr/bin/codesign", "--verify", "--strict", requirement, exe)
	cs.Env = env
	if cs.Run() != nil {
		return nil, domain.ErrDenied
	}
	r.Signed = true
	r.Stage = "cli-version"
	version, e := command(probe, "--version").Output()
	if e != nil || !bytes.HasPrefix(version, []byte("codex-cli ")) {
		return nil, domain.ErrDenied
	}
	r.Version = strings.TrimSpace(strings.TrimPrefix(string(version), "codex-cli "))
	if !domain.ID(r.Version) {
		r.Version = ""
		return nil, domain.ErrDenied
	}
	// Read the synthetic file inside the checkout, prove the adjacent control
	// file cannot be read and prove writes to the checkout are denied.
	r.Stage = "seatbelt-canaries"
	cfg := `permissions.minka42={filesystem={":minimal"="read",":workspace_roots"="read"},network={enabled=false}}`
	flags := []string{"-c", cfg, "-c", `default_permissions="minka42"`}
	check := []string{"sandbox", "-P", agent.PilotProfile, "--include-managed-config", "-C", work}
	check = append(check, flags...)
	check = append(check, "--", "/bin/sh", "-c", `set -eu
test "$(/bin/cat ./scope)" = "PILOT-42" || exit 11
if /bin/cat "$1" >/dev/null 2>&1; then exit 12; fi
if (printf x > ./write-check) 2>/dev/null; then exit 13; fi
printf bounded`, "minka-probe", filepath.Join(dir, "control"))
	out, e := command(probe, check...).Output()
	if e != nil || string(out) != "bounded" {
		return nil, domain.ErrDenied
	}
	if _, e = os.Lstat(filepath.Join(work, "write-check")); !os.IsNotExist(e) {
		return nil, domain.ErrDenied
	}
	r.Canaries = true
	r.Stage = "app-server"
	args := append([]string{"app-server", "--listen", "stdio://"}, flags...)
	for _, opt := range []string{`web_search="disabled"`, `approval_policy="on-request"`, `approvals_reviewer="user"`, `mcp_oauth_credentials_store="disabled"`, `project_doc_max_bytes=0`, `shell_environment_policy.inherit="none"`, `model_provider="openai"`, `analytics.enabled=false`, `check_for_update_on_startup=false`} {
		args = append(args, "-c", opt)
	}
	for _, feature := range []string{"hooks", "apps", "plugins", "memories", "computer_use", "browser_use", "image_generation", "shell_tool", "unified_exec", "multi_agent", "code_mode"} {
		args = append(args, "-c", "features."+feature+"=false")
	}
	cmd := command(ctx, args...)
	in, e := cmd.StdinPipe()
	if e != nil {
		return nil, domain.ErrDenied
	}
	stdout, e := cmd.StdoutPipe()
	if e != nil {
		in.Close()
		return nil, domain.ErrDenied
	}
	if cmd.Start() != nil {
		in.Close()
		stdout.Close()
		return nil, domain.ErrDenied
	}
	cleanup = false
	ch := &Channel{Reader: stdout, Writer: in, Directory: work, Checkout: pinned}
	ch.CloseFunc = sync.OnceValue(func() error {
		in.Close()
		stdout.Close()
		// The child is still owned and unreaped. Revoke its process group before
		// releasing the temporary checkout. No model-created commands are allowed.
		e := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Wait()
		closeErr := pinned.Close()
		if err := os.RemoveAll(d); err != nil || closeErr != nil || e != nil && e != syscall.ESRCH {
			return domain.ErrUnknown
		}
		return nil
	})
	return ch, nil
}
