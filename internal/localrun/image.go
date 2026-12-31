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

// The controller builds inert archives only. It never starts an OCI runtime.
type OCIImage struct {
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

// Distinct types keep the one-shot acceptance command out of the service plan.
type ValidationImage OCIImage

type ServiceImage struct {
	OCIImage
	Material pilot.ServiceMaterial `json:"material"`
}

func (v *ServiceImage) bound(t Ticket) bool {
	if v == nil || v.Purpose != "http-service" || !v.valid(t) || !t.Image.bound(t) {
		return false
	}
	m, check := v.Material, t.Image
	return domain.Digest(m.Handler) && domain.Digest(m.Source) && domain.Digest(m.CandidateSource) &&
		m.Source != m.CandidateSource && m.CandidateSource == t.Candidate.Files["main.go"] &&
		m.Path == t.Doc.Draft.Path && routePattern.MatchString(m.Path) &&
		v.Compile.CommandHash != check.Compile.CommandHash && v.Executable != check.Executable &&
		v.Executable != t.Binary && v.Config != check.Config && v.Layer != check.Layer && v.Manifest != check.Manifest && v.Archive != check.Archive
}

func (v *ValidationImage) bound(t Ticket) bool {
	return v != nil && v.Purpose == "acceptance-only" && (*OCIImage)(v).valid(t)
}

func (v *OCIImage) valid(t Ticket) bool {
	return v.Platform == "linux/arm64" && validReceipt(t, &v.Compile, 0) &&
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
	v, raw, err := assembleOCI(compiler, tests, executable, nil)
	return (*ValidationImage)(v), raw, err
}

func assembleOCI(compiler pilot.Receipt, tests string, executable []byte, material *pilot.ServiceMaterial) (*OCIImage, []byte, error) {
	if !domain.SHA(compiler.SHA) || !domain.Digest(tests) || compiler.Exit != 0 || len(executable) == 0 || len(executable) > 32<<20 {
		return nil, nil, domain.ErrCorrupt
	}
	v := &OCIImage{Purpose: "acceptance-only", Platform: "linux/arm64", Tests: tests, Compile: compiler, Executable: domain.Hash(executable)}
	type doc = map[string]any
	name, history := "verify", "Minka acceptance compiler"
	labels := doc{"org.opencontainers.image.revision": compiler.SHA, "io.minka.tests": v.Tests}
	cfg := doc{"User": "65532:65532", "Labels": labels}
	if material == nil {
		cfg["Cmd"] = []string{"-test.v", "-test.count=1", "-test.timeout=30s"}
	} else {
		if !domain.Digest(material.CandidateSource) || !domain.Digest(material.Handler) || !domain.Digest(material.Source) ||
			material.CandidateSource == material.Source || !routePattern.MatchString(material.Path) {
			return nil, nil, domain.ErrCorrupt
		}
		name, history, v.Purpose = "service", "Minka service compiler", "http-service"
		labels["io.minka.candidate-source"] = material.CandidateSource
		labels["io.minka.handler"] = material.Handler
		labels["io.minka.service-source"] = material.Source
		labels["io.minka.health-path"] = material.Path
		labels["io.minka.binary"] = v.Executable
		cfg["ExposedPorts"] = doc{"8080/tcp": doc{}}
	}
	labels["io.minka.purpose"] = v.Purpose
	cfg["Entrypoint"] = []string{"/" + name}
	layer, err := imageTar(map[string][]byte{name: executable}, 0555)
	if err != nil {
		return nil, nil, err
	}
	v.Layer = domain.Hash(layer)
	config, err := json.Marshal(doc{
		"os": "linux", "architecture": "arm64", "config": cfg,
		"rootfs":  doc{"type": "layers", "diff_ids": []string{v.Layer}},
		"history": []doc{{"created_by": history}},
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
	tag := "minka-" + name + ":" + compiler.SHA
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

func (e *engine) serviceImage(ctx context.Context, t Ticket, r review) (*ServiceImage, []byte, error) {
	if !t.Image.bound(t) || !validReceipt(t, t.Build, 0) || !validReceipt(t, t.QA, 3) {
		return nil, nil, domain.ErrCorrupt
	}
	dir, err := pilot.CheckoutLocal(ctx, e.work, r.plan)
	if err != nil {
		return nil, nil, err
	}
	defer dir.Close()
	rec, mat, exe, err := dir.ServiceBinary(ctx, *t.Candidate, r.plan)
	if err != nil {
		return nil, nil, err
	}
	v, raw, err := assembleOCI(rec, t.Doc.TestHash, exe, &mat)
	if err != nil {
		return nil, nil, err
	}
	img := &ServiceImage{OCIImage: *v, Material: mat}
	if !img.bound(t) {
		return nil, nil, domain.ErrCorrupt
	}
	return img, raw, nil
}
