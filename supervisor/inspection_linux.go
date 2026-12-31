//go:build linux

package supervisor

import (
	"bufio"
	"io"
	"os"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/obahamondev/Minka/internal/worker"
)

// HostInspection has no authorization semantics. No paths, account identifiers,
// authority responses or process environment are included in the report.
type HostInspection struct {
	Ready           bool            `json:"ready_for_admission"`
	ActiveProbe     bool            `json:"active_probe_performed"`
	Schema          string          `json:"schema"`
	Commit          string          `json:"controller_sha,omitempty"`
	Modified        *bool           `json:"modified,omitempty"`
	Kernel          string          `json:"kernel"`
	NonRoot         bool            `json:"non_root"`
	Namespaces      map[string]bool `json:"namespace_handles"`
	UserNamespaces  *bool           `json:"user_namespaces_enabled"`
	NoNewPrivs      *bool           `json:"process_no_new_privileges"`
	Seccomp         string          `json:"process_seccomp"`
	Bubblewrap      bool            `json:"bubblewrap_executable"`
	CgroupV2        bool            `json:"cgroup_v2"`
	Controllers     []string        `json:"available_controllers"`
	Delegated       bool            `json:"delegated_subtree"`
	Enabled         []string        `json:"delegated_controllers"`
	Kill            bool            `json:"cgroup_kill_present"`
	Launcher        bool            `json:"pinned_readonly_launcher"`
	Checker         bool            `json:"readonly_checker_tools"`
	AuthoritySocket bool            `json:"private_authority_socket"`
	Configuration   string          `json:"configuration"`
	Blockers        []string        `json:"blockers"`
}

var namespaceHandles = []string{"user", "net", "mnt", "pid", "ipc", "uts", "cgroup"}
var requiredControllers = []string{"cpu", "memory", "pids"}

func controllers(file string) []string {
	data, _ := os.ReadFile(file)
	out := []string{}
	fields := strings.Fields(string(data))
	for _, name := range requiredControllers {
		if slices.Contains(fields, name) {
			out = append(out, name)
		}
	}
	return out
}

func (h *HostInspection) processStatus(r io.Reader) {
	s := bufio.NewScanner(io.LimitReader(r, 65536))
	for s.Scan() {
		cols := strings.Fields(s.Text())
		if len(cols) != 2 {
			continue
		}
		switch cols[0] {
		case "NoNewPrivs:":
			if cols[1] == "1" || cols[1] == "0" {
				enabled := cols[1] == "1"
				h.NoNewPrivs = &enabled
			}
		case "Seccomp:":
			switch cols[1] {
			case "0":
				h.Seccomp = "disabled"
			case "1":
				h.Seccomp = "strict"
			case "2":
				h.Seccomp = "filter"
			}
		}
	}
}

// InspectHost never runs bwrap, opens a socket, creates a group, touches the
// ledger or requests an attestation. Install still verifies every live gate.
func InspectHost(profile, settingsFile string) HostInspection {
	h := HostInspection{Schema: "minka.linux.host.v1", NonRoot: os.Geteuid() != 0, Namespaces: map[string]bool{},
		Seccomp: "unknown", Configuration: "not_configured", Enabled: []string{}, Blockers: []string{}}
	if build, ok := debug.ReadBuildInfo(); ok {
		for _, s := range build.Settings {
			switch s.Key {
			case "vcs.revision":
				h.Commit = s.Value
			case "vcs.modified":
				v := s.Value == "true"
				h.Modified = &v
			}
		}
	}
	var kernel syscall.Utsname
	if syscall.Uname(&kernel) == nil {
		for _, c := range kernel.Release {
			if (c < '0' || c > '9') && c != '.' {
				break
			}
			h.Kernel += string(byte(c))
		}
	}
	if status, e := os.Open("/proc/self/status"); e == nil {
		h.processStatus(status)
		status.Close()
	}
	for _, name := range namespaceHandles {
		_, e := os.Stat("/proc/self/ns/" + name)
		h.Namespaces[name] = e == nil
	}
	if b, e := os.ReadFile("/proc/sys/user/max_user_namespaces"); e == nil {
		if n, e := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64); e == nil {
			enabled := n > 0
			h.UserNamespaces = &enabled
		}
	}
	if st, e := os.Lstat("/usr/bin/bwrap"); e == nil {
		h.Bubblewrap = st.Mode().IsRegular() && st.Mode().Perm()&0111 != 0 && st.Mode()&(0022|os.ModeSetuid|os.ModeSetgid) == 0
	}
	var fs syscall.Statfs_t
	h.CgroupV2 = syscall.Statfs("/sys/fs/cgroup", &fs) == nil && fs.Type == 0x63677270
	h.Controllers = controllers("/sys/fs/cgroup/cgroup.controllers")
	if profile != "" || settingsFile != "" {
		h.Configuration = "invalid"
		if p, e := worker.Read(profile); e == nil {
			if cfg, e := settings(settingsFile, p); e == nil {
				h.Configuration = "checked"
				h.AuthoritySocket = private(cfg.AuthoritySocket, os.ModeSocket)
				h.Checker = checkerReady(p.CheckerRoot)
				if f, e := pinnedLauncher(cfg); e == nil {
					h.Launcher = true
					f.Close()
				}
				if delegated(cfg.CgroupRoot) && syscall.Statfs(cfg.CgroupRoot, &fs) == nil && fs.Flags&1 == 0 {
					h.Delegated = true
					h.Enabled = controllers(cfg.CgroupRoot + "/cgroup.subtree_control")
					_, e := os.Stat(cfg.CgroupRoot + "/cgroup.kill")
					h.Kill = e == nil
				}
			}
		}
	}
	h.evaluate()
	return h
}

func (h *HostInspection) evaluate() {
	check := func(pass bool, code string) {
		if !pass {
			h.Blockers = append(h.Blockers, code)
		}
	}
	check(h.NonRoot, "requires_non_root")
	check(h.Bubblewrap, "bubblewrap_unavailable")
	check(h.UserNamespaces == nil || *h.UserNamespaces, "user_namespaces_disabled")
	for _, name := range namespaceHandles {
		check(h.Namespaces[name], "namespace_handle_"+name)
	}
	check(h.CgroupV2, "cgroup_v2_unavailable")
	if h.CgroupV2 {
		check(slices.Equal(h.Controllers, requiredControllers), "cgroup_controllers_unavailable")
	}
	if h.Configuration != "checked" {
		check(false, "operator_"+h.Configuration)
		return
	}
	check(h.Delegated, "subtree_unavailable")
	if h.Delegated {
		check(slices.Equal(h.Enabled, requiredControllers), "subtree_controllers_incomplete")
		check(h.Kill, "cgroup_kill_missing")
	}
	check(h.Launcher, "launcher_unverified")
	check(h.Checker, "checker_unverified")
	check(h.AuthoritySocket, "authority_socket_unverified")
}
