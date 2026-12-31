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
	service := done.Service
	if !service.bound(done) || service.Material.Path != "/pulse" {
		t.Fatal("missing service or health path")
	}
	svc, err := e.j.download(t.Context(), done.ID, done.Version, done.subject(), "service.oci.tar")
	if err != nil || verifyServiceImage(service, svc) != nil || verifyCheckImage(done.Image, svc) == nil || verifyServiceImage(service, raw) == nil {
		t.Fatal("invalid OCI service or accepted cross-purpose archive", err)
	}
	if _, err = e.j.download(t.Context(), done.ID, done.Version, domain.Hash([]byte("wrong")), "service.oci.tar"); !errors.Is(err, domain.ErrStale) {
		t.Fatal("stale service revision", err)
	}
	inspectServiceOCI(t, service, svc)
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
	rebuild, serviceAgain, err := e.serviceImage(t.Context(), done, rev)
	if err != nil || rebuild.Manifest != service.Manifest || rebuild.Material != service.Material || !bytes.Equal(svc, serviceAgain) {
		t.Fatal("service rebuild mismatch", err)
	}
	data, err := json.Marshal(map[string]any{"schema": "minka.arm64.check.v1", "controller_sha": done.Profile.Operator, "synthetic": true,
		"release_authorized": false, "ticket": done.ID, "revision": done.Revision, "design": done.Doc.Manifest, "candidate": done.Candidate.Head,
		"tests": done.Doc.TestHash, "accepted": done.QA.Passed, "validation": done.Image, "service": service, "rebuilds": 2})
	if err != nil {
		t.Fatal(err)
	}
	for name, b := range map[string][]byte{"validation.tar": raw, "service.tar": svc, "proof.json": data} {
		if err := os.WriteFile(filepath.Join(out, name), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func inspectServiceOCI(t *testing.T, svc *ServiceImage, raw []byte) {
	t.Helper()
	f := readArchive(t, raw, 0444)
	root := readArchive(t, f[blob(svc.Layer)], 0555)
	var cfg struct {
		OS, Architecture string
		Config           struct {
			User                 string
			Entrypoint, Cmd, Env []string
			Labels               map[string]string
			ExposedPorts         map[string]any
		}
	}
	if len(f) != 6 || len(root) != 1 || domain.Hash(root["service"]) != svc.Executable ||
		json.Unmarshal(f[blob(svc.Config)], &cfg) != nil || cfg.OS != "linux" || cfg.Architecture != "arm64" {
		t.Fatal("unexpected service layout")
	}
	c := cfg.Config
	if _, ok := c.ExposedPorts["8080/tcp"]; !ok || len(c.ExposedPorts) != 1 || c.User != "65532:65532" ||
		strings.Join(c.Entrypoint, " ") != "/service" || len(c.Cmd) != 0 || len(c.Env) != 0 ||
		c.Labels["io.minka.purpose"] != "http-service" || c.Labels["io.minka.handler"] != svc.Material.Handler ||
		c.Labels["io.minka.service-source"] != svc.Material.Source || c.Labels["io.minka.candidate-source"] != svc.Material.CandidateSource ||
		c.Labels["io.minka.health-path"] != svc.Material.Path || c.Labels["io.minka.tests"] != svc.Tests ||
		c.Labels["io.minka.binary"] != svc.Executable || c.Labels["org.opencontainers.image.revision"] != svc.Compile.SHA {
		t.Fatal("service runtime is not the reviewed command")
	}
}

func TestServiceArchiveRejectsSubstitution(t *testing.T) {
	h := func(s string) string { return domain.Hash([]byte(s)) }
	mat := pilot.ServiceMaterial{CandidateSource: h("candidate"), Handler: h("handler"), Source: h("adapter"), Path: "/pulse"}
	receipt := pilot.Receipt{SHA: strings.Repeat("d", 40)}
	v, data, err := assembleOCI(receipt, h("tests"), []byte("inert service data"), &mat)
	if err != nil {
		t.Fatal(err)
	}
	img := ServiceImage{*v, mat}
	if verifyServiceImage(&img, data) != nil {
		t.Fatal("valid service layout")
	}
	inspectServiceOCI(t, &img, data)
	for _, edit := range []func(*ServiceImage){
		func(s *ServiceImage) { s.Material.CandidateSource = h("other") },
		func(s *ServiceImage) { s.Material.Source = h("other") },
		func(s *ServiceImage) { s.Material.Handler = h("other") },
		func(s *ServiceImage) { s.Material.Path = "/other" },
		func(s *ServiceImage) { s.Tests = h("other") },
		func(s *ServiceImage) { s.Executable = h("other") },
		func(s *ServiceImage) { s.Purpose = "acceptance-only" },
		func(s *ServiceImage) { s.Manifest = h("other") },
		func(s *ServiceImage) { s.Compile.SHA = strings.Repeat("f", 40) },
	} {
		other := img
		edit(&other)
		if verifyServiceImage(&other, data) == nil {
			t.Fatal("substituted service material")
		}
	}
	extra := append(bytes.Clone(data), 0)
	img.Archive, img.Bytes = domain.Hash(extra), len(extra)
	if verifyServiceImage(&img, extra) == nil {
		t.Fatal("rehashed trailing data")
	}
}
