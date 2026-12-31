package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/obahamondev/Minka/internal/domain"
)

func TestLocalBrowserTargetsOnlyBoundHTTPS(t *testing.T) {
	t.Setenv("BROWSER", "unexpected")
	t.Setenv("TEST_OPERATOR_CONFIG", "private")
	const good = "https://127.0.0.1:53820"
	for system, bin := range map[string]string{"linux": "/usr/bin/xdg-open", "darwin": "/usr/bin/open"} {
		cmd, err := localBrowserCommand(system, good)
		if err != nil || cmd.Path != bin || len(cmd.Args) != 2 || cmd.Args[1] != good {
			t.Fatalf("unexpected target for %s", system)
		}
		for _, kv := range cmd.Env {
			if strings.HasPrefix(kv, "TEST_OPERATOR_CONFIG=") || strings.HasPrefix(kv, "BROWSER=") {
				t.Fatal("unexpected operator environment")
			}
		}
	}
	for _, bad := range []string{"", "https://localhost:8443", "https://127.0.0.1:0", "https://127.0.0.1:08443", "https://127.0.0.1:65536", good + "/", good + "?token=x", good + "@example.test", "http://127.0.0.1:8443"} {
		if cmd, err := localBrowserCommand("darwin", bad); cmd != nil || !errors.Is(err, domain.ErrDenied) {
			t.Fatalf("accepted %s", bad)
		}
	}
}

func TestHostedBrowserDeniedBeforeBootstrap(t *testing.T) {
	state := filepath.Join(t.TempDir(), "absent")
	err := serveConsole(context.Background(), []string{"-mode", "hosted", "-origin", "https://example.test", "-tls-cert", "chain", "-tls-key", "key", "-state", state, "-open-browser"})
	if !errors.Is(err, domain.ErrDenied) {
		t.Fatalf("hosted mode returned %v", err)
	}
	if _, err := os.Stat(state); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("created hosted state")
	}
}
