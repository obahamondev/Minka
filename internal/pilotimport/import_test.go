package pilotimport

import (
	"bytes"
	"flag"
	"github.com/obahamondev/Minka"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/portable"
	"os"
	"path/filepath"
	"testing"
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
