package main

import (
	"github.com/obahamondev/Minka/internal/domain"
	"os"
	"testing"
)

func TestPortableCommands(t *testing.T) {
	t.Chdir(t.TempDir())
	if e := os.Mkdir("workflows", 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile("workflows/mvp.yaml", []byte("mode: production"), 0600); e != nil {
		t.Fatal(e)
	}
	for _, args := range [][]string{{"version"}, {"validate"}} {
		if e := run(t.Context(), args); e != nil {
			t.Fatal(e)
		}
	}
	for _, args := range [][]string{{"validate", "-workflow", "workflows/mvp.yaml"}, {"list"}, {"status", "-id", domain.Key("missing")}, {"recover"}, {"bogus"}} {
		if e := run(t.Context(), args); e == nil {
			t.Fatal(args)
		}
	}
	if _, e := os.Stat(".minka"); !os.IsNotExist(e) {
		t.Fatal("created missing state")
	}
	for _, raw := range []string{"\x1b[2J", "text\u202esecret", "\rrewritten", "\x00", "\xff"} {
		if e := displayArtifact([]byte(raw)); e == nil {
			t.Fatal("unsafe control accepted")
		}
	}
}
