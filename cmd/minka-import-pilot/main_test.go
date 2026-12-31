package main

import (
	"bytes"
	"errors"
	"flag"
	"github.com/obahamondev/Minka/internal/pilotimport"
	"testing"
)

func TestPilotCLI(t *testing.T) {
	var out bytes.Buffer
	if e := pilotimport.Run(t.Context(), []string{"-h"}, &out); !errors.Is(e, flag.ErrHelp) || !bytes.Contains(out.Bytes(), []byte("-packet-sha256")) {
		t.Fatal("help")
	}
	if e := pilotimport.Run(t.Context(), []string{"-state", "untrusted", "-packet", "untrusted"}, &out); e == nil {
		t.Fatal("ambiguous source")
	}
	out.Reset()
	if e := pilotimport.Run(t.Context(), []string{"-unexpected=private-marker"}, &out); e == nil || bytes.Contains([]byte(e.Error()), []byte("private-marker")) || bytes.Contains(out.Bytes(), []byte("private-marker")) {
		t.Fatal("untrusted flag leaked")
	}
}
