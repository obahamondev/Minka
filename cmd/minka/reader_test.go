package main

import (
	"errors"
	"github.com/obahamondev/Minka/internal/domain"
	"testing"
)

func TestIssueSessionRejectsGeneralServeOptions(t *testing.T) {
	for _, flags := range [][]string{
		{"-listen", "0.0.0.0:0"},
		{"-listen", "127.0.0.1:8443"},
		{"-open-browser"},
		{"-login-providers", "login.json"},
		{"-tls-cert", "chain.pem", "-tls-key", "private.key"},
		{"-mode", "hosted", "-origin", "https://test.invalid", "-listen", "127.0.0.1:4443", "-tls-cert", "chain.pem", "-tls-key", "private.key"},
	} {
		args := []string{"serve", "-listen", "127.0.0.1:0", "-github-reader-stdin", "-tracker-bindings", "private", "-state", "control", "-observe", "window"}
		if err := run(t.Context(), append(args, flags...)); !errors.Is(err, domain.ErrDenied) {
			t.Fatal("unapproved interface reached credential path", flags[0], err)
		}
	}
}
