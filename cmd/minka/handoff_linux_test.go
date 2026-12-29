//go:build linux

package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/obahamondev/Minka/internal/domain"
)

func TestHandoffCommandHasNoMutationOrApprovalOptions(t *testing.T) {
	for _, opt := range []string{"-permit", "-activate", "-approve", "-manifest", "-lease", "-run", "-auto", "-token", "-model", "-apply", "-allow-network", "-commit", "-skip-checks"} {
		var out bytes.Buffer
		if err := handoffReview(t.Context(), []string{opt, "private-value"}, &out); !errors.Is(err, domain.ErrInvalid) || out.Len() != 0 {
			t.Fatal(opt, err)
		}
	}
	var out bytes.Buffer
	if err := handoffReview(t.Context(), []string{"--help"}, &out); err != nil || !strings.Contains(out.String(), "-expect") || !strings.Contains(out.String(), "-reviewer") {
		t.Fatal("missing help", err)
	}
}
