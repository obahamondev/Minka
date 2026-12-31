package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestRejectsOtherInputs(t *testing.T) {
	dir := t.TempDir()
	var out bytes.Buffer
	for _, args := range [][]string{nil, {dir, "apply"}, {dir}} {
		if run(args, &out) != 2 || out.Len() != 0 {
			t.Fatal("unexpected approval")
		}
	}
	if err := os.Symlink("service.tar", filepath.Join(dir, "proof.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "service.tar"), []byte("foreign"), 0600); err != nil {
		t.Fatal(err)
	}
	root, e := os.OpenRoot(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	if _, e = read(root, "proof.json", 1024); e == nil {
		t.Fatal("link read")
	}
	if _, e = read(root, "service.tar", 1); e == nil {
		t.Fatal("oversize read")
	}
	if _, e = read(root, "../outside", 1024); e == nil {
		t.Fatal("unscoped read")
	}
}
