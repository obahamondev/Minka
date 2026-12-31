package awstarget

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
)

// Same Linux ARM64 scanner as the reviewed, standard-library-only profile.
// New tools, new dependencies or a new compiler require a separate review.
const (
	trivyArchiveID = "sha256:fd74c0251b136a68532f1cdbe38c3a52c2da1b4f11b0b81f643babfbc36ca595"
	trivyBinaryID  = "sha256:e6534bc9ee81c177b0c780eb555fa738e76f5d3206a359ae3493f2c1b3721c2c"
)

// ScanEvidence is ephemeral. Only ScanFacts digests and counts are signed.
// The external attestor still verifies actual tool bytes, command flags,
// issuer and separate feed provenance. These local checks detect mismatches.
type ScanEvidence struct{ report, metadata []byte }

func NewScanEvidence(report, metadata []byte) ScanEvidence {
	if len(report) > 2<<20 || len(metadata) > 64<<10 {
		return ScanEvidence{}
	}
	return ScanEvidence{bytes.Clone(report), bytes.Clone(metadata)}
}
func (ScanEvidence) String() string   { return "[private scan]" }
func (ScanEvidence) GoString() string { return "[private scan]" }

// Allow additional scanner-specific fields. Reject duplicate aliases, invalid
// UTF-8, excessive nesting, non-objects and ambiguous trailing input.
func scanObject(raw []byte, v any) bool {
	var obj map[string]json.RawMessage
	return domain.Strict(raw, &obj) == nil && json.Unmarshal(raw, v) == nil
}
func (e ScanEvidence) check(s ScanFacts, f ServiceFacts, sbom []byte) error {
	if s.Scanner != trivyBinaryID || s.ScannerArchive != trivyArchiveID || !domain.Digest(s.Database) || s.Database != s.CorroboratedDB ||
		s.Report != domain.Hash(e.report) || s.DatabaseMetadata != domain.Hash(e.metadata) || s.SBOM != domain.Hash(sbom) {
		return domain.ErrStale
	}
	var meta struct {
		Version               int
		UpdatedAt, NextUpdate time.Time
	}
	if !scanObject(e.metadata, &meta) || meta.Version != 2 || meta.UpdatedAt.IsZero() || meta.NextUpdate.IsZero() {
		return domain.ErrCorrupt
	}
	start := meta.UpdatedAt.Unix()
	if start <= 0 || start > s.Scanned || s.Expires > meta.NextUpdate.Unix() || s.Expires-start > 86400 {
		return domain.ErrStale
	}
	var trivy struct {
		SchemaVersion int
		ArtifactType  string
		Metadata      struct{ ImageID string }
		Results       []struct {
			Target, Type    string
			Packages        []struct{ Name, Version string }
			Vulnerabilities []struct{ Severity string }
			Secrets         []json.RawMessage
		}
	}
	if !scanObject(e.report, &trivy) || trivy.SchemaVersion != 2 || trivy.ArtifactType != "container_image" || trivy.Metadata.ImageID != f.Config {
		return domain.ErrCorrupt
	}
	count, lower := 0, 0
	for _, r := range trivy.Results {
		if len(r.Secrets) != 0 {
			return domain.ErrDenied
		}
		for _, v := range r.Vulnerabilities {
			if v.Severity != "LOW" && v.Severity != "MEDIUM" {
				return domain.ErrDenied
			}
			lower++
		}
		for _, pkg := range r.Packages {
			if r.Type != "gobinary" || strings.TrimPrefix(r.Target, "/") != "service" || pkg.Name != "stdlib" || strings.TrimPrefix(pkg.Version, "v") != "1.26.12" {
				return domain.ErrDenied
			}
			count++
		}
	}
	if count != 1 || lower != s.LowMedium {
		return domain.ErrStale
	}
	var bom struct {
		BomFormat, SpecVersion string
		Metadata               struct{ Component struct{ Type string } }
		Components             []struct{ Name, Version, Type string }
	}
	if !scanObject(sbom, &bom) || bom.BomFormat != "CycloneDX" || bom.SpecVersion == "" || bom.Metadata.Component.Type != "container" {
		return domain.ErrCorrupt
	}
	libraries, files := 0, 0
	for _, c := range bom.Components {
		switch c.Name {
		case "stdlib":
			if c.Type != "library" || strings.TrimPrefix(c.Version, "v") != "1.26.12" {
				return domain.ErrStale
			}
			libraries++
		case "service", "/service":
			if c.Type != "file" && c.Type != "application" {
				return domain.ErrStale
			}
			files++
		default:
			return domain.ErrDenied
		}
	}
	if libraries != 1 || files > 1 {
		return domain.ErrCorrupt
	}
	return nil
}
