//go:build !linux

package main

import (
	"errors"
	"testing"

	"github.com/obahamondev/Minka/internal/domain"
)

func TestNativeConsoleDoesNotEnterWorker(t *testing.T) {
	for _, args := range [][]string{
		{"doctor", "-json", "-app", "-worker", "missing"},
		{"codex", "run", "-worker", "missing"},
	} {
		if err := run(t.Context(), args); !errors.Is(err, domain.ErrDenied) {
			t.Fatalf("%s did not fail closed: %v", args[0], err)
		}
	}
}
