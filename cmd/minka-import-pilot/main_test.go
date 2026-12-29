package main

import (
	"bytes"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"testing"
)

func TestPilotCLI(t *testing.T) {
	var out bytes.Buffer
	if e := run(t.Context(), []string{"-h"}, &out); !errors.Is(e, flag.ErrHelp) || !bytes.Contains(out.Bytes(), []byte("-packet-sha256")) {
		t.Fatal("help")
	}
	if e := run(t.Context(), []string{"-state", "untrusted", "-packet", "untrusted"}, &out); e == nil {
		t.Fatal("ambiguous source")
	}
	dir := t.TempDir()
	if e := os.Chmod(dir, 0700); e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(dir, "transfer")
	sample := []byte("synthetic test data")
	if e := save(path, sample); e != nil {
		t.Fatal(e)
	}
	if e := save(path, []byte("different")); e == nil {
		t.Fatal("replaced transfer")
	}
	if data, e := read(path, true); e != nil || !bytes.Equal(sample, data) {
		t.Fatal("transfer changed", e)
	}
	if e := os.Chmod(path, 0644); e != nil {
		t.Fatal(e)
	}
	if _, e := read(path, true); e == nil {
		t.Fatal("public file accepted")
	}
}
