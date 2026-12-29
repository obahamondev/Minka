package main

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

func TestRestrictedProcess(t *testing.T) {
	if !unprivileged() {
		t.Fatal("missing uid, capability or syscall constraints")
	}
	var st syscall.Statfs_t
	if syscall.Statfs("/src", &st) != nil || st.Flags&1 == 0 {
		t.Fatal("source root is writable")
	}
	if err := os.WriteFile("/src/probe", []byte("no"), 0600); !errors.Is(err, syscall.EROFS) && !errors.Is(err, syscall.EACCES) {
		t.Fatal("source write did not fail closed")
	}
}
func TestNoHostAuthority(t *testing.T) {
	for _, name := range []string{"/var/run/docker.sock", "/run/docker.sock", "/root", "/home/runner", "/github", "/src/.git", "/src/.env", "/tmp/home/.aws", "/tmp/home/.codex"} {
		if _, e := os.Lstat(name); !errors.Is(e, os.ErrNotExist) {
			t.Fatal("unexpected host path")
		}
	}
	for _, s := range os.Environ() {
		key, _, _ := strings.Cut(s, "=")
		for _, fragment := range []string{"TOKEN", "CREDENTIAL", "SECRET", "PASSWORD", "AWS_", "ACTIONS_", "GITHUB_", "OPENAI_", "CODEX_", "DOCKER_", "SSH_"} {
			if strings.Contains(strings.ToUpper(key), fragment) {
				t.Fatal("unexpected credential environment")
			}
		}
	}
}
func TestNoExternalInterface(t *testing.T) {
	b, e := os.ReadFile("/proc/net/dev")
	if e != nil {
		t.Fatal(e)
	}
	count := 0
	for line := range strings.SplitSeq(string(b), "\n") {
		name, _, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		if strings.TrimSpace(name) != "lo" {
			t.Fatal("external interface")
		}
		count++
	}
	if count != 1 {
		t.Fatal("network namespace unverifiable")
	}
}
func TestLimits(t *testing.T) {
	read := func(file string) string {
		b, e := os.ReadFile("/sys/fs/cgroup/" + file)
		if e != nil {
			t.Fatal("a cgroup v2 runner is required")
		}
		return strings.TrimSpace(string(b))
	}
	parse := func(s string) int64 {
		n, e := strconv.ParseInt(s, 10, 64)
		if e != nil || n < 1 {
			t.Fatal("missing limit")
		}
		return n
	}
	cpu := strings.Fields(read("cpu.max"))
	if len(cpu) != 2 || parse(cpu[0]) > 2*parse(cpu[1]) || parse(read("memory.max")) > 1<<30 || parse(read("pids.max")) > 96 {
		t.Fatal("unbounded resource")
	}
	var st syscall.Statfs_t
	if syscall.Statfs("/tmp", &st) != nil || st.Type != 0x01021994 || st.Blocks*uint64(st.Bsize) > 512<<20 {
		t.Fatal("temporary store outside budget")
	}
}
