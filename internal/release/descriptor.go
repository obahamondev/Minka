package release

import (
	"context"
	"github.com/obahamondev/Minka/internal/domain"
)

// Descriptor is the wire format produced by the protected Actions job.
type Descriptor struct {
	Type       string                             `json:"type"`
	Source     string                             `json:"source_sha"`
	Registry   string                             `json:"registry_ref"`
	Digest     string                             `json:"digest"`
	Profile    string                             `json:"build_profile_hash"`
	Run        string                             `json:"build_run_id"`
	SBOM       string                             `json:"sbom_ref"`
	Scan       string                             `json:"security_scan"`
	Provenance string                             `json:"provenance_ref"`
	Required   []struct{ ID, SHA, Status string } `json:"required_checks"`
}

// ProvenanceVerifier must authenticate the bundle against a pinned issuer,
// workflow, repository, run, source and immutable subject. Hash equality
// alone cannot establish any of those trust decisions.
type ProvenanceVerifier func(context.Context, Descriptor, []byte) error

func Import(ctx context.Context, raw, bundle, sbom []byte, expectedRun, final, profile, registry string, checks []Check, verify ProvenanceVerifier) (Artifact, error) {
	var d Descriptor
	if domain.Strict(raw, &d) != nil || d.Type != "oci" || d.Run != expectedRun || d.Registry != registry+"@"+d.Digest || d.Provenance != domain.Hash(bundle) || d.SBOM != domain.Hash(sbom) || len(bundle) == 0 || len(sbom) == 0 || verify == nil {
		return Artifact{}, domain.ErrDenied
	}
	if len(d.Required) != 1 || d.Required[0].ID != "final-checks" || d.Required[0].SHA != final || d.Required[0].Status != "passed" {
		return Artifact{}, domain.ErrDenied
	}
	a := Artifact{Type: d.Type, Source: d.Source, BuildRun: d.Run, Digest: d.Digest, RegistryRef: d.Registry, BuildProfile: d.Profile, Provenance: d.Provenance, SBOM: d.SBOM, Scan: d.Scan, Checks: checks}
	if e := a.Validate(final, profile, []string{"final-checks"}); e != nil {
		return Artifact{}, e
	}
	if e := verify(ctx, d, bundle); e != nil {
		return Artifact{}, e
	}
	return a, nil
}
