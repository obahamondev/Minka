package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/obahamondev/Minka/integrations/aws"
)

func TestInspectorReadOnly(t *testing.T) {
	dir := t.TempDir()
	altered := filepath.Join(dir, "bad")
	if err := os.WriteFile(altered, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(dir, "link")
	if err := os.Symlink(altered, alias); err != nil {
		t.Fatal(err)
	}
	if _, e := read(alias, 1<<20); e == nil {
		t.Fatal("followed a symlink")
	}
	for _, args := range [][]string{nil, {altered}, {dir, altered}, {altered, altered}, {altered, alias}, {"--publish", altered, altered}} {
		var out bytes.Buffer
		if err := inspect(args, &out); err == nil || out.Len() != 0 {
			t.Fatal("unexpected success")
		}
	}
}
func TestInspectorHistory(t *testing.T) {
	archive, receipt := os.Getenv("MINKA_QUALIFIED_OCI"), os.Getenv("MINKA_QUALIFIED_PROOF")
	if archive == "" && receipt == "" {
		t.Skip("private evidence not supplied")
	}
	var out bytes.Buffer
	if e := inspect([]string{archive, receipt}, &out); e != nil {
		t.Fatal(e)
	}
	var p awstarget.HistoricalComparison
	if json.Unmarshal(out.Bytes(), &p) != nil || p.Service.Manifest != awstarget.LabManifest || len(p.Smoke) != 3 || len(p.Blockers) == 0 || p.Cloud || p.Released {
		t.Fatal("historical result was not separated from release authority")
	}
}
