package awstarget

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"io"
	"regexp"
	"strings"

	"github.com/obahamondev/Minka/internal/domain"
)

// ServiceFacts identifies immutable bytes, not a grant or a live release.
type ServiceFacts struct {
	Archive    string `json:"archive"`
	Manifest   string `json:"manifest"`
	Config     string `json:"config"`
	Layer      string `json:"layer"`
	Executable string `json:"binary"`
	Candidate  string `json:"candidate"`
	Tests      string `json:"tests"`
	Path       string `json:"path"`
	Bytes      int    `json:"bytes"`
}

// The approved compiler emits one plain USTAR layer and a config. Never
// extract anything to a filesystem, invoke a shell or run a candidate.
type serviceBytes struct {
	facts    ServiceFacts
	manifest []byte
	blobs    [2][]byte // config, application layer
}

func members(raw []byte, n int, mode int64) (map[string][]byte, error) {
	rd := bytes.NewReader(raw)
	tr := tar.NewReader(rd)
	out := make(map[string][]byte, n)
	previous := ""
	offset := 0
	for i := 0; i < n; i++ {
		h, err := tr.Next()
		if err != nil || h.Format != tar.FormatUSTAR || h.Typeflag != tar.TypeReg || h.Name <= previous ||
			h.Linkname != "" || h.Mode != mode || h.Size < 1 || h.Size > int64(rd.Len()) || h.Uid != 0 || h.Gid != 0 || h.ModTime.Unix() != 0 {
			return nil, domain.ErrCorrupt
		}
		previous = h.Name
		start := len(raw) - rd.Len()
		var canonical bytes.Buffer
		header := tar.Header{Typeflag: tar.TypeReg, Name: h.Name, Mode: mode, Size: h.Size, ModTime: h.ModTime, Format: tar.FormatUSTAR}
		if start != offset+512 || tar.NewWriter(&canonical).WriteHeader(&header) != nil || !bytes.Equal(raw[offset:start], canonical.Bytes()) {
			return nil, domain.ErrCorrupt
		}
		end := start + int(h.Size)
		offset = (end + 511) &^ 511
		if offset > len(raw) || !zeroPadding(raw[end:offset]) {
			return nil, domain.ErrCorrupt
		}
		out[h.Name] = raw[start:end:end]
	}
	if _, err := tr.Next(); err != io.EOF || rd.Len() != 0 || len(raw) != offset+1024 || !zeroPadding(raw[offset:]) {
		return nil, domain.ErrCorrupt
	}
	return out, nil
}

func zeroPadding(b []byte) bool {
	for _, c := range b {
		if c != 0 {
			return false
		}
	}
	return true
}

type descriptor struct {
	Media  string `json:"mediaType"`
	Digest string `json:"digest"`
	Size   int    `json:"size"`
}

func (d descriptor) get(files map[string][]byte, media string) []byte {
	if !domain.Digest(d.Digest) || d.Media != media || d.Size <= 0 {
		return nil
	}
	b := files["blobs/sha256/"+d.Digest[7:]]
	if len(b) != d.Size || domain.Hash(b) != d.Digest {
		return nil
	}
	return b
}

var pulseRoute = regexp.MustCompile("^/[a-z][a-z0-9_-]{0,40}$")

func openService(raw []byte, pin string) (*serviceBytes, error) {
	if len(raw) == 0 || len(raw) > 48<<20 || domain.Hash(raw) != pin {
		return nil, domain.ErrCorrupt
	}
	raw = bytes.Clone(raw)
	fs, err := members(raw, 6, 0444)
	if err != nil || string(fs["oci-layout"]) != `{"imageLayoutVersion":"1.0.0"}` {
		return nil, domain.ErrCorrupt
	}
	var index struct {
		Schema int    `json:"schemaVersion"`
		Media  string `json:"mediaType"`
		Images []struct {
			descriptor
			Platform    struct{ OS, Architecture string }
			Annotations map[string]string
		} `json:"manifests"`
	}
	if domain.Strict(fs["index.json"], &index) != nil || index.Schema != 2 || index.Media != "application/vnd.oci.image.index.v1+json" || len(index.Images) != 1 {
		return nil, domain.ErrCorrupt
	}
	ref := index.Images[0]
	m := ref.get(fs, ociManifest)
	if ref.Platform.OS != "linux" || ref.Platform.Architecture != "arm64" || !singleImage(m) {
		return nil, domain.ErrDenied
	}
	var manifest struct {
		Schema int    `json:"schemaVersion"`
		Media  string `json:"mediaType"`
		Config descriptor
		Layers []descriptor
	}
	if domain.Strict(m, &manifest) != nil || len(manifest.Layers) != 1 {
		return nil, domain.ErrCorrupt
	}
	cfg := manifest.Config.get(fs, ociConfig)
	layer := manifest.Layers[0].get(fs, "application/vnd.oci.image.layer.v1.tar")
	if len(cfg) > 64<<10 || len(layer) > 33<<20 {
		return nil, domain.ErrCorrupt
	}
	var config struct {
		OS, Architecture string
		Config           struct {
			User         string
			Entrypoint   []string
			Labels       map[string]string
			ExposedPorts map[string]json.RawMessage
		}
		RootFS struct {
			Type string
			IDs  []string `json:"diff_ids"`
		}
		History []struct {
			By string `json:"created_by"`
		}
	}
	if domain.Strict(cfg, &config) != nil || config.OS != "linux" || config.Architecture != "arm64" || config.Config.User != "65532:65532" ||
		len(config.Config.Entrypoint) != 1 || config.Config.Entrypoint[0] != "/service" || len(config.Config.ExposedPorts) != 1 || string(config.Config.ExposedPorts["8080/tcp"]) != "{}" ||
		config.RootFS.Type != "layers" || len(config.RootFS.IDs) != 1 || config.RootFS.IDs[0] != manifest.Layers[0].Digest ||
		len(config.History) != 1 || config.History[0].By != "Minka service compiler" {
		return nil, domain.ErrDenied
	}
	l := config.Config.Labels
	rev := l["org.opencontainers.image.revision"]
	path := l["io.minka.health-path"]
	if len(l) != 8 || !domain.SHA(rev) || l["io.minka.purpose"] != "http-service" || !pulseRoute.MatchString(path) ||
		l["io.minka.candidate-source"] == l["io.minka.service-source"] {
		return nil, domain.ErrDenied
	}
	for _, n := range []string{"binary", "tests", "candidate-source", "handler", "service-source"} {
		if !domain.Digest(l["io.minka."+n]) {
			return nil, domain.ErrCorrupt
		}
	}
	tag := "minka-service:" + rev
	if len(ref.Annotations) != 2 || ref.Annotations["org.opencontainers.image.ref.name"] != rev || ref.Annotations["io.containerd.image.name"] != "docker.io/library/"+tag {
		return nil, domain.ErrStale
	}
	var compat []struct {
		Config           string
		RepoTags, Layers []string
	}
	if domain.Strict(fs["manifest.json"], &compat) != nil || len(compat) != 1 || len(compat[0].Layers) != 1 || len(compat[0].RepoTags) != 1 ||
		compat[0].RepoTags[0] != tag || compat[0].Config != "blobs/sha256/"+strings.TrimPrefix(manifest.Config.Digest, "sha256:") ||
		compat[0].Layers[0] != "blobs/sha256/"+manifest.Layers[0].Digest[7:] {
		return nil, domain.ErrCorrupt
	}
	inner, err := members(layer, 1, 0555)
	exe := inner["service"]
	if err != nil || len(exe) < 64 || len(exe) > 32<<20 || !bytes.Equal(exe[:6], []byte{0x7f, 'E', 'L', 'F', 2, 1}) ||
		exe[18] != 183 || exe[19] != 0 || domain.Hash(exe) != l["io.minka.binary"] {
		return nil, domain.ErrCorrupt
	}
	return &serviceBytes{
		facts: ServiceFacts{Archive: pin, Manifest: ref.Digest, Config: manifest.Config.Digest, Layer: manifest.Layers[0].Digest, Executable: domain.Hash(exe),
			Candidate: rev, Tests: l["io.minka.tests"], Path: path, Bytes: len(raw)},
		manifest: m, blobs: [2][]byte{cfg, layer},
	}, nil
}
