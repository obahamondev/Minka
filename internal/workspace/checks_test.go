//go:build linux

package workspace

import (
	"errors"
	"github.com/obahamondev/Minka/internal/domain"
	"io"
	"strings"
	"testing"
)

func TestCheckedInputs(t *testing.T) {
	src := []byte("package main")
	tests := []byte("package main")
	r := Check{Run: domain.Key("r"), Node: "local_build", Policy: domain.Key("p"), Input: domain.Key("i"), Epoch: 1, Head: strings.Repeat("1", 40), Source: domain.Hash(src)}
	if _, e := r.command(src, nil); e != nil {
		t.Fatal(e)
	}
	if _, e := r.command(src, tests); e == nil {
		t.Fatal("tests injected into build")
	}
	if _, e := (Checker{}).Run(t.Context(), r, src, nil); !errors.Is(e, domain.ErrDenied) {
		t.Fatal(e)
	}
	r.Node = "qa_execute"
	r.Tests = domain.Hash(tests)
	if _, e := r.command(src, tests); e != nil {
		t.Fatal(e)
	}
	if _, e := r.command(src, []byte("other")); e == nil {
		t.Fatal("modified tests")
	}
	if _, e := r.command([]byte("other"), tests); e == nil {
		t.Fatal("modified candidate")
	}
	r.Node = "anything"
	if _, e := r.command(src, tests); e == nil {
		t.Fatal("unknown command")
	}
	var b limitedLog
	if _, e := io.Copy(&b, io.LimitReader(strings.NewReader(strings.Repeat("x", 1<<20+1)), 1<<20+1)); !errors.Is(e, domain.ErrBudget) {
		t.Fatal(e)
	}
}
