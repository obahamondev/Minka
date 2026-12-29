package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEvidenceNeverOverwritesOrTrustsInput(t *testing.T) {
	out := filepath.Join(t.TempDir(), "review.zip")
	if err := createEvidenceFile(out, []byte("keep")); err != nil {
		t.Fatal(err)
	}
	if err := createEvidenceFile(out, []byte("replace")); err == nil {
		t.Fatal("overwrote evidence")
	}
	for _, args := range [][]string{{"-check-actions"}, {"-review-out", out}, {"-receipt-stdin", "-review-out", out}, {"-receipt-stdin", "unexpected"}} {
		if err := evidence(t.Context(), args, strings.NewReader("{}")); err == nil {
			t.Fatal(args)
		}
	}
	data, err := os.ReadFile(out)
	s, statErr := os.Stat(out)
	if err != nil || statErr != nil || string(data) != "keep" || s.Mode().Perm()&0077 != 0 {
		t.Fatal("corrupted or shared output")
	}
}
