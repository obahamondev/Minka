package awstarget

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
)

func fileSet(t *testing.T, mode int64, files map[string][]byte) []byte {
	t.Helper()
	var data bytes.Buffer
	tr := tar.NewWriter(&data)
	var names []string
	for name := range files {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, n := range names {
		b := files[n]
		if err := tr.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: n, Mode: mode, Size: int64(len(b)), ModTime: time.Unix(0, 0), Format: tar.FormatUSTAR}); err != nil {
			t.Fatal(err)
		}
		if _, err := tr.Write(b); err != nil {
			t.Fatal(err)
		}
	}
	if err := tr.Close(); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

func dataJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Minimal marker bytes for parser and transport tests. No executable is generated.
func sampleArchive(t *testing.T, revision, kind string, padding int) []byte {
	t.Helper()
	fake := make([]byte, 64+padding)
	copy(fake, []byte{0x7f, 'E', 'L', 'F', 2, 1})
	fake[18] = 183
	layer := fileSet(t, 0555, map[string][]byte{"service": fake})
	cfg := dataJSON(t, map[string]any{"architecture": "arm64", "os": "linux", "config": map[string]any{
		"User": "65532:65532", "Entrypoint": []string{"/service"}, "ExposedPorts": map[string]any{"8080/tcp": struct{}{}},
		"Labels": map[string]string{"io.minka.binary": domain.Hash(fake), "io.minka.tests": domain.Key("cases"),
			"io.minka.candidate-source": domain.Key("candidate"), "io.minka.handler": domain.Key("route"), "io.minka.service-source": domain.Key("service"),
			"io.minka.purpose": kind, "io.minka.health-path": "/pulse", "org.opencontainers.image.revision": revision}},
		"rootfs": map[string]any{"type": "layers", "diff_ids": []string{domain.Hash(layer)}}, "history": []map[string]string{{"created_by": "Minka service compiler"}}})
	tag := "minka-service:" + revision
	m := []byte(fmt.Sprintf(`{"schemaVersion":2,"mediaType":%q,"config":{"mediaType":%q,"digest":%q,"size":%d},"layers":[{"mediaType":"application/vnd.oci.image.layer.v1.tar","digest":%q,"size":%d}]}`, ociManifest, ociConfig, domain.Hash(cfg), len(cfg), domain.Hash(layer), len(layer)))
	index := []byte(fmt.Sprintf(`{"schemaVersion":2,"mediaType":"application/vnd.oci.image.index.v1+json","manifests":[{"mediaType":%q,"digest":%q,"size":%d,"platform":{"architecture":"arm64","os":"linux"},"annotations":{"io.containerd.image.name":%q,"org.opencontainers.image.ref.name":%q}}]}`, ociManifest, domain.Hash(m), len(m), "docker.io/library/"+tag, revision))
	file := func(b []byte) string { return "blobs/sha256/" + domain.Hash(b)[7:] }
	legacy := dataJSON(t, []map[string]any{{"RepoTags": []string{tag}, "Config": file(cfg), "Layers": []string{file(layer)}}})
	return fileSet(t, 0444, map[string][]byte{file(cfg): cfg, file(layer): layer, file(m): m, "oci-layout": []byte(`{"imageLayoutVersion":"1.0.0"}`), "index.json": index, "manifest.json": legacy})
}

func TestOfflineOCI(t *testing.T) {
	rev := strings.Repeat("a", 40)
	raw := sampleArchive(t, rev, "http-service", 0)
	pin := domain.Hash(raw)
	image, err := openService(raw, pin)
	if err != nil || image.facts.Candidate != rev || image.facts.Path != "/pulse" {
		t.Fatal(err)
	}
	for name, b := range map[string][]byte{"qa": sampleArchive(t, rev, "acceptance-only", 0), "wrong-platform": bytes.Replace(raw, []byte("arm64"), []byte("amd64"), 1),
		"retagged": bytes.ReplaceAll(raw, []byte("minka-service:"), []byte("minka-testing:")), "trailing": append(bytes.Clone(raw), 1),
		"truncated": raw[:len(raw)-1024], "changed-entry": bytes.Replace(raw, []byte("65532:65532"), []byte("00000:00000"), 1)} {
		if _, err := openService(b, domain.Hash(b)); err == nil {
			t.Fatal("accepted", name)
		}
	}
	if _, err := openService(raw, domain.Key("another")); err == nil {
		t.Fatal("unbound archive")
	}
	clear(raw)
	if domain.Hash(image.blobs[0]) != image.facts.Config || domain.Hash(image.blobs[1]) != image.facts.Layer {
		t.Fatal("inputs changed in flight")
	}
}

func TestPinnedQualification(t *testing.T) {
	if os.Getenv("MINKA_QUALIFIED_OCI") == "" && os.Getenv("MINKA_QUALIFIED_PROOF") == "" {
		t.Skip("requires private historical inputs")
	}
	raw, e := os.ReadFile(os.Getenv("MINKA_QUALIFIED_OCI"))
	if e != nil {
		t.Fatal("archive unavailable")
	}
	receipt, e := os.ReadFile(os.Getenv("MINKA_QUALIFIED_PROOF"))
	if e != nil {
		t.Fatal("receipt unavailable")
	}
	p, e := CompareLab(raw, receipt)
	if e != nil || p.Cloud || p.Released || !p.FreshAtTest || p.Service.Path != "/pulse" || p.Service.Manifest != "sha256:dd24848b8d0486576f907f32d530b1ed749f95b701ce823b09711064947de609" || len(p.Blockers) == 0 {
		t.Fatal(e)
	}
	if _, e := CompareLab(raw, bytes.Replace(receipt, []byte("review_pending\": true"), []byte("review_pending\": false"), 1)); e == nil {
		t.Fatal("mutated receipt")
	}
	raw[520] ^= 1
	if _, e := CompareLab(raw, receipt); e == nil {
		t.Fatal("mutated layer")
	}
}
