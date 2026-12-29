package pilotimport

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/obahamondev/Minka"
	"github.com/obahamondev/Minka/internal/console"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/portable"
)

func TestPinnedTicketIndependentOfDirectory(t *testing.T) {
	t.Chdir(t.TempDir())
	if e := os.Mkdir("testdata", 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile("testdata/model-pilot.json", []byte("unexpected file"), 0600); e != nil {
		t.Fatal(e)
	}
	b := minka.PortableTicket()
	if domain.Hash(b) != portable.TicketHash {
		t.Fatal("built-in ticket mismatch")
	}
	b[0] ^= 1
	if domain.Hash(minka.PortableTicket()) != portable.TicketHash {
		t.Fatal("shared mutable ticket")
	}
}
func TestPrivatePacket(t *testing.T) {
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
	if data, e := readPacket(path); e != nil || !bytes.Equal(sample, data) {
		t.Fatal("transfer changed", e)
	}
	if e := os.Chmod(path, 0644); e != nil {
		t.Fatal(e)
	}
	if _, e := readPacket(path); e == nil {
		t.Fatal("public file accepted")
	}
	if e := os.Chmod(path, 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.Link(path, filepath.Join(dir, "copy")); e != nil {
		t.Fatal(e)
	}
	if _, e := readPacket(path); e == nil {
		t.Fatal("hard-linked packet accepted")
	}
}

func TestStageFlags(t *testing.T) {
	root, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	if e = os.Chmod(root, 0700); e != nil {
		t.Fatal(e)
	}
	stage, smoke := filepath.Join(root, "stage.zip"), filepath.Join(root, "smoke.zip")
	for _, p := range []string{stage, smoke} {
		if e = save(p, []byte("local parsing only")); e != nil {
			t.Fatal(e)
		}
	}
	read := func(catalog string, args ...string) bool {
		var v releaseFlags
		f := flag.NewFlagSet("release", flag.ContinueOnError)
		v.bind(f)
		if e := f.Parse(args); e != nil {
			t.Fatal(e)
		}
		rec, e := v.read(f, catalog, 29)
		return rec != nil && e == nil
	}
	args := []string{"-stage-zip", stage, "-smoke-zip", smoke, "-prebuilt-digest", domain.Key("prebuilt"), "-release-run", "31"}
	if !read(root, args...) || read("", args...) || read(root, args[:6]...) || read(root, "-stage-zip", "") {
		t.Fatal("delivery flag scope")
	}
	args[7] = "29"
	if read(root, args...) {
		t.Fatal("candidate and release run confused")
	}
	args[7] = "31"
	if e = os.Chmod(smoke, 0644); e != nil {
		t.Fatal(e)
	}
	if read(root, args...) {
		t.Fatal("nonprivate delivery accepted")
	}
}

func TestPrivateDestination(t *testing.T) {
	target := console.PilotTarget{Workspace: rand.Text(), Project: rand.Text(), Owner: rand.Text(), Policy: domain.Key("policy")}
	d := console.EvidenceTarget{Schema: "minka.evidence.destination.v1", Workspace: target.Workspace, Project: target.Project, Owner: target.Owner, Policy: target.Policy, Digest: target.Pin()}
	data, e := json.Marshal(d)
	if e != nil {
		t.Fatal(e)
	}
	f := flag.NewFlagSet("destination", flag.ContinueOnError)
	f.String("project", "", "")
	check := func(payload string, ok bool) {
		t.Helper()
		got, e := readDestination(strings.NewReader(payload), f)
		if (e == nil) != ok || ok && got != target || !ok && got != (console.PilotTarget{}) {
			t.Fatal("invalid target decision", e)
		}
	}
	raw := string(data)
	check(raw+"\n", true)
	check("", false)
	check(strings.Replace(raw, d.Owner, rand.Text(), 1), false)
	check(strings.Replace(raw, "\"owner\"", "\"Owner\"", 1), false)
	check(strings.Replace(raw, d.Project, rand.Text(), 1), false)
	check(strings.Replace(raw, d.Schema, "unrecognized", 1), false)
	check(raw+strings.Repeat(" ", 1025), false)
	check(raw+raw, false)
	check("{\"model\":\"untrusted\","+raw[1:], false)
	check("{\"owner\":\"different\","+raw[1:], false)
	if e := f.Parse([]string{"-project", ""}); e != nil {
		t.Fatal(e)
	}
	check(raw, false)
}
