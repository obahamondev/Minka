package localrun

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/pilot"
)

// ValidationImage is a portable one-shot test, never the loopback service.
// No Docker daemon, registry, model or container entry point runs on the host.
type ValidationImage struct {
	Purpose    string        `json:"purpose"`
	Platform   string        `json:"platform"`
	Compile    pilot.Receipt `json:"compile"`
	Tests      string        `json:"tests"`
	Executable string        `json:"executable"`
	Layer      string        `json:"layer"`
	Config     string        `json:"config"`
	Manifest   string        `json:"manifest"`
	Archive    string        `json:"archive"`
	Bytes      int           `json:"bytes"`
}

func (v *ValidationImage) bound(t Ticket) bool {
	return v != nil && v.Purpose == "acceptance-only" && v.Platform == "linux/arm64" && validReceipt(t, &v.Compile, 0) &&
		t.Build != nil && t.QA != nil && v.Compile.CommandHash != t.Build.CommandHash && v.Compile.CommandHash != t.QA.CommandHash &&
		v.Tests == t.Doc.TestHash && domain.Digest(v.Tests) && domain.Digest(v.Executable) && domain.Digest(v.Layer) &&
		domain.Digest(v.Config) && domain.Digest(v.Manifest) && domain.Digest(v.Archive) && v.Bytes > 0 && v.Bytes <= 48<<20
}

// Keep the tar header order, epoch, owner and metadata reproducible. All
// names are internal constants or typed lowercase SHA-256 values.
func imageTar(files map[string][]byte, mode int64) ([]byte, error) {
	var buf bytes.Buffer
	w := tar.NewWriter(&buf)
	for _, name := range slices.Sorted(maps.Keys(files)) {
		b := files[name]
		h := tar.Header{Typeflag: tar.TypeReg, Name: name, Mode: mode, Size: int64(len(b)), ModTime: time.Unix(0, 0), Format: tar.FormatUSTAR}
		if err := w.WriteHeader(&h); err != nil {
			return nil, err
		}
		if _, err := w.Write(b); err != nil {
			return nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func blob(hash string) string { return "blobs/sha256/" + strings.TrimPrefix(hash, "sha256:") }

func makeImage(compiler pilot.Receipt, tests string, executable []byte) (*ValidationImage, []byte, error) {
	if !domain.SHA(compiler.SHA) || !domain.Digest(tests) || compiler.Exit != 0 || len(executable) == 0 || len(executable) > 32<<20 {
		return nil, nil, domain.ErrCorrupt
	}
	v := &ValidationImage{Purpose: "acceptance-only", Platform: "linux/arm64", Tests: tests, Compile: compiler, Executable: domain.Hash(executable)}
	layer, err := imageTar(map[string][]byte{"verify": executable}, 0555)
	if err != nil {
		return nil, nil, err
	}
	v.Layer = domain.Hash(layer)
	type doc = map[string]any
	config, err := json.Marshal(doc{
		"os": "linux", "architecture": "arm64",
		"config": doc{"User": "65532:65532", "Entrypoint": []string{"/verify"}, "Cmd": []string{"-test.v", "-test.count=1", "-test.timeout=30s"},
			"Labels": doc{"org.opencontainers.image.revision": compiler.SHA, "io.minka.tests": v.Tests, "io.minka.purpose": v.Purpose}},
		"rootfs":  doc{"type": "layers", "diff_ids": []string{v.Layer}},
		"history": []doc{{"created_by": "Minka acceptance compiler"}},
	})
	if err != nil {
		return nil, nil, err
	}
	v.Config = domain.Hash(config)
	const media = "application/vnd.oci.image."
	manifest, err := json.Marshal(doc{"schemaVersion": 2, "mediaType": media + "manifest.v1+json",
		"config": doc{"mediaType": media + "config.v1+json", "size": len(config), "digest": v.Config},
		"layers": []doc{{"mediaType": media + "layer.v1.tar", "size": len(layer), "digest": v.Layer}}})
	if err != nil {
		return nil, nil, err
	}
	v.Manifest = domain.Hash(manifest)
	tag := "minka-verify:" + compiler.SHA
	index, err := json.Marshal(doc{"schemaVersion": 2, "mediaType": media + "index.v1+json", "manifests": []doc{{
		"mediaType": media + "manifest.v1+json", "size": len(manifest), "digest": v.Manifest, "platform": doc{"os": "linux", "architecture": "arm64"},
		"annotations": doc{"org.opencontainers.image.ref.name": compiler.SHA, "io.containerd.image.name": "docker.io/library/" + tag}}}})
	if err != nil {
		return nil, nil, err
	}
	// The Docker compatibility index points to the exact same blobs.
	legacy, err := json.Marshal([]doc{{"Config": blob(v.Config), "RepoTags": []string{tag}, "Layers": []string{blob(v.Layer)}}})
	if err != nil {
		return nil, nil, err
	}
	raw, err := imageTar(map[string][]byte{"oci-layout": []byte("{\"imageLayoutVersion\":\"1.0.0\"}"),
		"index.json": index, "manifest.json": legacy, blob(v.Manifest): manifest, blob(v.Config): config, blob(v.Layer): layer}, 0444)
	if err != nil {
		return nil, nil, err
	}
	v.Archive = domain.Hash(raw)
	v.Bytes = len(raw)
	return v, raw, nil
}

func (e *engine) image(ctx context.Context, t Ticket, r review) (*ValidationImage, []byte, error) {
	if !validReceipt(t, t.Build, 0) || !validReceipt(t, t.QA, 3) {
		return nil, nil, domain.ErrCorrupt
	}
	dir, err := pilot.CheckoutLocal(ctx, e.work, r.plan)
	if err != nil {
		return nil, nil, err
	}
	defer dir.Close()
	rec, exe, err := dir.ValidationBinary(ctx, *t.Candidate, r.item, t.Doc.TestHash)
	if err != nil {
		return nil, nil, err
	}
	return makeImage(rec, t.Doc.TestHash, exe)
}
