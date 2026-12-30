package localrun

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/pilot"
)

func readArchive(t *testing.T, b []byte, mode int64) map[string][]byte {
	t.Helper()
	tr := tar.NewReader(bytes.NewReader(b))
	files := map[string][]byte{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil || h.Typeflag != tar.TypeReg || !filepath.IsLocal(h.Name) || h.Mode != mode || h.ModTime.Unix() != 0 || files[h.Name] != nil || h.Size > 48<<20 {
			t.Fatal("unexpected archive entry", err)
		}
		content, err := io.ReadAll(tr)
		if err != nil || len(content) != int(h.Size) {
			t.Fatal("short archive entry")
		}
		files[h.Name] = content
	}
	return files
}

func assertImage(t *testing.T, v *ValidationImage, b []byte) {
	t.Helper()
	if v == nil || len(b) != v.Bytes || domain.Hash(b) != v.Archive {
		t.Fatal("bad validation archive")
	}
	f := readArchive(t, b, 0444)
	if len(f) != 6 {
		t.Fatal("unexpected files", len(f))
	}
	var layout struct{ ImageLayoutVersion string }
	type descriptor struct {
		Digest, MediaType string
		Size              int
	}
	var index struct {
		SchemaVersion int
		Manifests     []descriptor
	}
	var manifest struct {
		SchemaVersion int
		Config        descriptor
		Layers        []descriptor
	}
	var docker []struct {
		Config           string
		Layers, RepoTags []string
	}
	var config struct {
		OS, Architecture string
		Config           struct {
			Entrypoint, Cmd, Env []string
			User                 string
			Labels               map[string]string
		}
		RootFS struct {
			DiffIDs []string `json:"diff_ids"`
		}
	}
	read := func(d descriptor, pin, media string) []byte {
		data := f[blob(d.Digest)]
		if d.Digest != pin || d.Size != len(data) || domain.Hash(data) != pin || d.MediaType != "application/vnd.oci.image."+media {
			t.Fatal("unbound descriptor", media)
		}
		return data
	}
	if json.Unmarshal(f["oci-layout"], &layout) != nil || layout.ImageLayoutVersion != "1.0.0" ||
		json.Unmarshal(f["index.json"], &index) != nil || index.SchemaVersion != 2 || len(index.Manifests) != 1 ||
		json.Unmarshal(read(index.Manifests[0], v.Manifest, "manifest.v1+json"), &manifest) != nil || manifest.SchemaVersion != 2 || len(manifest.Layers) != 1 ||
		json.Unmarshal(read(manifest.Config, v.Config, "config.v1+json"), &config) != nil || config.OS != "linux" || config.Architecture != "arm64" ||
		config.Config.User != "65532:65532" || len(config.Config.Env) != 0 || strings.Join(config.Config.Entrypoint, " ") != "/verify" ||
		strings.Join(config.Config.Cmd, " ") != "-test.v -test.count=1 -test.timeout=30s" || config.Config.Labels["io.minka.tests"] != v.Tests ||
		config.Config.Labels["org.opencontainers.image.revision"] != v.Compile.SHA || strings.Join(config.RootFS.DiffIDs, " ") != v.Layer {
		t.Fatal("image boundary")
	}
	if json.Unmarshal(f["manifest.json"], &docker) != nil || len(docker) != 1 || docker[0].Config != blob(v.Config) ||
		strings.Join(docker[0].RepoTags, " ") != "minka-verify:"+v.Compile.SHA || strings.Join(docker[0].Layers, " ") != blob(v.Layer) {
		t.Fatal("different Docker index")
	}
	rootfs := readArchive(t, read(manifest.Layers[0], v.Layer, "layer.v1.tar"), 0555)
	if len(rootfs) != 1 || domain.Hash(rootfs["verify"]) != v.Executable {
		t.Fatal("invalid rootfs")
	}
}

func TestImageReproducible(t *testing.T) {
	rec := pilot.Receipt{SHA: strings.Repeat("9", 40)}
	tests := domain.Hash([]byte("contract"))
	v, b, err := makeImage(rec, tests, []byte("inert unit test data"))
	if err != nil {
		t.Fatal(err)
	}
	assertImage(t, v, b)
	rec.DurationMS = 100
	_, again, err := makeImage(rec, tests, []byte("inert unit test data"))
	if err != nil || !bytes.Equal(again, b) {
		t.Fatal("wall time contaminated digest")
	}
	other, _, err := makeImage(rec, domain.Hash([]byte("modified")), []byte("inert unit test data"))
	if err != nil || other.Manifest == v.Manifest {
		t.Fatal("tests not pinned")
	}
	rec.Exit = 1
	if _, _, err := makeImage(rec, tests, []byte("inert unit test data")); !errors.Is(err, domain.ErrCorrupt) {
		t.Fatal("accepted failed compile")
	}
}

// Only the synthetic, repository-pinned qualification job may export a local
// proof for a container check. No application path accepts an output folder.
func imageRun(t *testing.T) (string, string) {
	t.Helper()
	if os.Getenv("MINKA_VERIFY_ARM") != "1" {
		return testProfile.Operator, ""
	}
	sha := os.Getenv("GITHUB_SHA")
	root := os.Getenv("RUNNER_TEMP")
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("GITHUB_REPOSITORY") != "obahamondev/Minka" || os.Getenv("GITHUB_REF") != "refs/heads/codex/readiness-review" ||
		!domain.SHA(sha) || !filepath.IsAbs(root) {
		t.Fatal("unexpected image job")
	}
	out := filepath.Join(root, "arm-validation")
	if err := os.Mkdir(out, 0700); err != nil {
		t.Fatal(err)
	}
	return sha, out
}

func checkValidation(t *testing.T, e *engine, done Ticket, out string) {
	t.Helper()
	if !done.Image.bound(done) {
		t.Fatal("missing validation task")
	}
	raw, err := e.j.download(t.Context(), done.ID, done.Version, done.subject(), "validation.oci.tar")
	if err != nil {
		t.Fatal(err)
	}
	assertImage(t, done.Image, raw)
	pin := *done.Image
	pin.Tests = domain.Hash([]byte("stale"))
	if pin.bound(done) {
		t.Fatal("stale approval")
	}
	if _, err = e.j.download(t.Context(), done.ID, done.Version, domain.Hash([]byte("wrong")), "validation.oci.tar"); !errors.Is(err, domain.ErrStale) {
		t.Fatal("wrong subject", err)
	}
	if out == "" {
		return
	}
	rev, err := done.verifyReview()
	if err != nil {
		t.Fatal(err)
	}
	second, again, err := e.image(t.Context(), done, rev)
	if err != nil || second.Manifest != done.Image.Manifest || !bytes.Equal(again, raw) {
		t.Fatal("independent rebuild mismatch", err)
	}
	data, err := json.Marshal(map[string]any{"schema": "minka.arm64.check.v1", "controller_sha": done.Profile.Operator, "synthetic": true,
		"release_authorized": false, "ticket": done.ID, "revision": done.Revision, "design": done.Doc.Manifest, "candidate": done.Candidate.Head,
		"tests": done.Doc.TestHash, "accepted": done.QA.Passed, "validation": done.Image, "rebuilds": 2})
	if err != nil {
		t.Fatal(err)
	}
	for name, b := range map[string][]byte{"validation.tar": raw, "proof.json": data} {
		if err := os.WriteFile(filepath.Join(out, name), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
}
