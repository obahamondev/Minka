//go:build linux

package supervisor

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestInspectWithoutAuthority(t *testing.T) {
	dir := t.TempDir()
	// No installation, connection, ledger, lease or arbitrary error text.
	for _, name := range []string{"", filepath.Join(dir, "private-profile")} {
		h := InspectHost(name, name)
		b, err := json.Marshal(h)
		if err != nil || strings.Contains(string(b), dir) || h.Ready || h.ActiveProbe || h.Launcher || h.Checker || h.AuthoritySocket || len(h.Blockers) == 0 {
			t.Fatal("unexpected observation")
		}
		if name == "" && !slices.Contains(h.Blockers, "operator_not_configured") || name != "" && !slices.Contains(h.Blockers, "operator_invalid") {
			t.Fatal("missing configuration blocker")
		}
	}
	if entries, e := os.ReadDir(dir); e != nil || len(entries) > 0 {
		t.Fatal("inspection wrote to operator state")
	}
}

func TestInventoryCannotAdmit(t *testing.T) {
	h := HostInspection{Configuration: "checked", NonRoot: true, Namespaces: map[string]bool{}, Bubblewrap: true, CgroupV2: true, Delegated: true, Kill: true,
		Controllers: []string{"cpu", "memory", "pids"}, Enabled: []string{"cpu", "memory", "pids"}, Launcher: true, Checker: true, AuthoritySocket: true}
	for _, name := range namespaceHandles {
		h.Namespaces[name] = true
	}
	h.processStatus(strings.NewReader("Name:\tprivate\nNoNewPrivs:\t1\nSeccomp:\t2\n"))
	h.evaluate()
	if len(h.Blockers) != 0 || h.Ready || h.ActiveProbe || h.Seccomp != "filter" || h.NoNewPrivs == nil || !*h.NoNewPrivs {
		t.Fatal("static inventory must not authorize a worker")
	}
	h.Kill = false
	h.Enabled = []string{"cpu", "memory"}
	h.Launcher = false
	h.Namespaces["net"] = false
	h.evaluate()
	for _, want := range []string{"subtree_controllers_incomplete", "cgroup_kill_missing", "launcher_unverified", "namespace_handle_net"} {
		if !slices.Contains(h.Blockers, want) {
			t.Fatal("missing", want)
		}
	}
}
