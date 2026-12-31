package release

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"

	"github.com/obahamondev/Minka/internal/catalogcheck"
	"github.com/obahamondev/Minka/internal/catalogwork"
	"github.com/obahamondev/Minka/internal/domain"
)

// CatalogManifest is the inventory reviewed before packaging. Its approval
// field is the earlier SPEC decision. A distinct human release decision must
// pin the digest of these bytes and the sealed artifact before any upload.
type CatalogManifest struct {
	Version    int               `json:"version"`
	Base       string            `json:"base_sha"`
	Source     string            `json:"source_sha"`
	Root       string            `json:"candidate_root"`
	Spec       string            `json:"spec_digest"`
	Decision   string            `json:"approval_id"`
	Candidate  string            `json:"candidate_digest"`
	Policy     string            `json:"policy_digest"`
	Proof      string            `json:"ci_proof"`
	Run        int64             `json:"ci_run"`
	Attempt    int               `json:"ci_attempt"`
	Team       string            `json:"team"`
	Project    string            `json:"project"`
	Supabase   string            `json:"supabase_ref"`
	Files      map[string]string `json:"files"`
	Frontend   []string          `json:"frontend_files"`
	Migrations []string          `json:"migration_files"`
	Storage    []string          `json:"storage_policy_files"`
	Package    string            `json:"go_package"`
}

func inventory(base, source, spec, decision, proof string, run int64, attempt int, files map[string]string) (CatalogManifest, error) {
	var empty CatalogManifest
	if !domain.SHA(base) || !domain.SHA(source) || source == base || !domain.Digest(spec) || !domain.Digest(decision) || !domain.Digest(proof) || run <= 0 || attempt <= 0 || len(files) != len(catalogwork.Paths()) {
		return empty, domain.ErrInvalid
	}
	for _, path := range catalogwork.Paths() {
		if !domain.Digest(files[path]) {
			return empty, domain.ErrInvalid
		}
	}
	for path, expected := range catalogwork.Digests(catalogwork.Infrastructure()) {
		if files[path] != expected {
			return empty, domain.ErrStale
		}
	}
	return CatalogManifest{
		Version: 2, Base: base, Source: source, Root: catalogwork.Root, Spec: spec, Decision: decision,
		Candidate: domain.Key("cat18.candidate.v1", spec, files), Policy: catalogwork.Policy(), Proof: proof, Run: run, Attempt: attempt,
		Team: CatalogVercelTeam, Project: CatalogVercelProject, Supabase: CatalogSupabaseRef, Files: maps.Clone(files),
		Frontend:   []string{"public/index.html", "public/app.js", "public/theme.css"},
		Migrations: []string{"supabase/migrations/20261229063118_catalog_items.sql"},
		Storage:    []string{"supabase/migrations/20261229063137_catalog_storage.sql"}, Package: ".",
	}, nil
}

// ReviewCatalogSource is called after validating the original operator journal
// and re-reading the exact public check pair. It sends no credentials.
func ReviewCatalogSource(base, spec, decision, candidate string, files map[string]string, ci catalogcheck.Evidence) ([]byte, error) {
	if !ci.Matches(base, files) {
		return nil, domain.ErrDenied
	}
	m, e := inventory(base, ci.SHA, spec, decision, ci.Proof, ci.Run, ci.Attempt, files)
	if e != nil || m.Candidate != candidate {
		return nil, domain.ErrDenied
	}
	return json.Marshal(m)
}

// Strictly canonical JSON keeps the review digest stable in a workflow input.
// A self-reported proof never substitutes for the remote attestation below.
func parseCatalog(raw []byte, digest, base, source string) (CatalogManifest, error) {
	var m, empty CatalogManifest
	if len(raw) > 16384 || domain.Hash(raw) != digest || domain.Strict(raw, &m) != nil || m.Source != source || m.Base != base {
		return empty, domain.ErrDenied
	}
	exact, e := inventory(base, source, m.Spec, m.Decision, m.Proof, m.Run, m.Attempt, m.Files)
	if e != nil {
		return empty, e
	}
	canonical, e := json.Marshal(exact)
	if e != nil || !bytes.Equal(canonical, raw) {
		return empty, domain.ErrDenied
	}
	return exact, nil
}

func VerifyCatalogSource(ctx context.Context, raw []byte, digest, base, source string) error {
	m, e := parseCatalog(raw, digest, base, source)
	if e != nil {
		return e
	}
	ci, e := catalogcheck.Verify(ctx, m.Base, m.Source, m.Run, m.Attempt, m.Files)
	if e != nil {
		return e
	}
	if ci.Proof != m.Proof || !ci.Matches(base, m.Files) {
		return domain.ErrDenied
	}
	return nil
}
