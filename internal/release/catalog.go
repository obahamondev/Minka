// R5 isolates the personal Vercel/Supabase sandbox from other applications.
// This importer does not grant deployment authority; the existing Broker remains
// responsible for binding, operation permit, reconciliation and promotion.
package release

import (
	"context"
	"net/url"
	"regexp"
	"slices"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
)

const (
	CatalogVercelTeam    = "team_Uh5rQpSSvJP0ncjAS5Vn2zrM"
	CatalogVercelProject = "prj_6nBk4IYymYbCLqYbSEplzsPGtORZ"
	CatalogSupabaseRef   = "yzrifpghghdkvsszairu"
	CatalogRegistry      = "vercel://" + CatalogVercelTeam + "/" + CatalogVercelProject
)

type CatalogBuild struct {
	Version  int    `json:"version"`
	Source   string `json:"source_sha"`
	Manifest string `json:"manifest_digest"`
	Digest   string `json:"artifact_digest"`
	Run      string `json:"build_run"`
	Team     string `json:"team"`
	Project  string `json:"project"`
	Supabase string `json:"supabase_ref"`
	Spec     string `json:"spec_digest"`
}

type CatalogApproval struct {
	Source, Manifest, Spec, Run, BuildProfile string
}

type CatalogProvenanceVerifier func(context.Context, CatalogBuild, []byte) error

// ImportCatalogBuild trusts only a separately authenticated CI artifact from
// the exact reviewed commit. The callback must validate repository, workflow,
// run/attempt, SHA, build artifact and independent required checks; mere hash
// equality or agent-generated JSON is insufficient.
func ImportCatalogBuild(ctx context.Context, raw []byte, approved CatalogApproval, checks []Check, verify CatalogProvenanceVerifier) (Artifact, error) {
	var b CatalogBuild
	if domain.Strict(raw, &b) != nil || b.Version != 1 || b.Team != CatalogVercelTeam || b.Project != CatalogVercelProject || b.Supabase != CatalogSupabaseRef || b.Source != approved.Source || b.Manifest != approved.Manifest || b.Spec != approved.Spec || b.Run != approved.Run || !domain.SHA(b.Source) || !domain.Digest(b.Manifest) || !domain.Digest(b.Digest) || !domain.Digest(b.Spec) || !domain.ID(b.Run) || !domain.Digest(approved.BuildProfile) || verify == nil {
		return Artifact{}, domain.ErrDenied
	}
	required := []string{"catalog-source", "catalog-go-ci", "catalog-vercel-build"}
	if err := CheckSet(required, b.Source, checks); err != nil {
		return Artifact{}, err
	}
	if err := verify(ctx, b, raw); err != nil {
		return Artifact{}, err
	}
	a := Artifact{Type: "vercel_prebuilt", Source: b.Source, BuildRun: b.Run, Digest: b.Digest, RegistryRef: CatalogRegistry + "@" + b.Digest, BuildProfile: approved.BuildProfile, Provenance: domain.Hash(raw), Scan: "not_applicable", Checks: checks}
	if err := a.Validate(approved.Source, approved.BuildProfile, required); err != nil {
		return Artifact{}, err
	}
	return a, nil
}

type CatalogHTTPCheck struct {
	ID     string    `json:"id"`
	Status int       `json:"status"`
	Proof  string    `json:"body_digest"`
	At     time.Time `json:"at"`
}

type CatalogSmoke struct {
	CatalogBuild
	Profile         string             `json:"smoke_contract,omitempty"`
	Deployment      string             `json:"deployment_id"`
	URL             string             `json:"url"`
	Target          string             `json:"target"`
	State           string             `json:"provider_state"`
	TrafficPromoted *bool              `json:"traffic_promoted"`
	Verified        time.Time          `json:"verified_at"`
	SmokeState      string             `json:"smoke_state"`
	SyntheticItem   string             `json:"synthetic_item_id"`
	Checks          []CatalogHTTPCheck `json:"checks"`
	Finished        time.Time          `json:"smoke_finished_at"`
}

var catalogHost = regexp.MustCompile("^[a-z0-9][a-z0-9-]{1,100}\\.vercel\\.app$")
var catalogDeployment = regexp.MustCompile("^dpl_[A-Za-z0-9_-]{1,120}$")
var catalogItem = regexp.MustCompile("^[A-Za-z0-9_-]{1,120}$")

// ValidateCatalogSmoke checks structure/identity, not authenticity. The raw
// receipt must also be authenticated against the approved hosted deployment
// and independent smoke job that actually exercised it.
func ValidateCatalogSmoke(raw []byte, expected CatalogBuild, now time.Time) (CatalogSmoke, error) {
	var s CatalogSmoke
	if domain.Strict(raw, &s) != nil || s.CatalogBuild != expected || expected.Version != 1 || !domain.SHA(expected.Source) || !domain.Digest(expected.Manifest) || !domain.Digest(expected.Spec) || !domain.Digest(expected.Digest) || !domain.ID(expected.Run) || expected.Team != CatalogVercelTeam || expected.Project != CatalogVercelProject || expected.Supabase != CatalogSupabaseRef || !catalogDeployment.MatchString(s.Deployment) || s.State != "READY" || s.TrafficPromoted == nil || *s.TrafficPromoted || !slices.Contains([]string{"production", "staging"}, s.Target) || s.SmokeState != "passed" || !catalogItem.MatchString(s.SyntheticItem) || s.Verified.IsZero() || s.Finished.Before(s.Verified) || s.Finished.After(now) {
		return CatalogSmoke{}, domain.ErrDenied
	}
	u, e := url.Parse(s.URL)
	if e != nil || u.Scheme != "https" || !catalogHost.MatchString(u.Host) || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || s.URL != "https://"+u.Host {
		return CatalogSmoke{}, domain.ErrDenied
	}
	required := map[string][]int{
		"frontend": {200}, "ready": {200}, "owner-list": {200},
		"anonymous-create": {401, 403, 404}, "owner-create": {200, 201},
		"owner-read": {200}, "owner-update": {200}, "owner-reload": {200},
		"other-owner-list": {200}, "other-owner-read": {403, 404}, "other-owner-update": {403, 404},
		"anonymous-update": {401, 403, 404}, "owner-after-denials": {200},
		"owner-storage-upload": {200, 201}, "owner-storage-fetch": {200},
		"other-owner-storage": {403, 404}, "anonymous-storage": {401, 403, 404},
	}
	if s.Profile != "" {
		if s.Profile != CatalogHTTPProfile || len(s.Checks) != len(catalogHTTPOrder) {
			return CatalogSmoke{}, domain.ErrDenied
		}
		for _, id := range []string{"frontend-script", "frontend-style", "login-page", "owner-storage-after-denials"} {
			required[id] = []int{200}
		}
		for _, id := range []string{"anonymous-list", "anonymous-read", "anonymous-upload"} {
			required[id] = []int{401, 403, 404}
		}
		required["other-owner-upload"] = []int{403, 404}
	}
	seen := map[string]string{}
	cursor := s.Verified
	for i, c := range s.Checks {
		if s.Profile == CatalogHTTPProfile && (c.ID != catalogHTTPOrder[i] || (c.ID == "owner-storage-after-denials" && c.Proof != seen["owner-storage-fetch"])) {
			return CatalogSmoke{}, domain.ErrDenied
		}
		allowed, ok := required[c.ID]
		if !ok || seen[c.ID] != "" || !slices.Contains(allowed, c.Status) || !domain.Digest(c.Proof) || c.At.Before(cursor) || c.At.After(s.Finished) {
			return CatalogSmoke{}, domain.ErrDenied
		}
		cursor = c.At
		seen[c.ID] = c.Proof
	}
	if len(seen) != len(required) {
		return CatalogSmoke{}, domain.ErrDenied
	}
	return s, nil
}

// Receipts without a smoke profile are historical, structural v1 records.
// The release path always requires the ordered v2 profile and the separately
// reviewed manifest. No v1 receipt is upgraded by inference.
const CatalogHTTPProfile = "catalog.http.v2"

var catalogHTTPOrder = [...]string{
	"frontend", "frontend-script", "frontend-style", "login-page", "ready",
	"anonymous-list", "owner-list", "anonymous-create", "owner-create", "owner-read",
	"owner-update", "owner-reload", "other-owner-list", "anonymous-read", "other-owner-read",
	"other-owner-update", "anonymous-update", "owner-after-denials", "owner-storage-upload",
	"owner-storage-fetch", "other-owner-storage", "anonymous-storage", "other-owner-upload",
	"anonymous-upload", "owner-storage-after-denials",
}

// ValidateCatalogReleaseSmoke ties HTTP evidence to the exact public bytes
// from the reviewed source. The caller must independently authenticate the
// control revision, build provenance, staged deployment and hosted job.
func ValidateCatalogReleaseSmoke(raw, review []byte, controller string, expected CatalogBuild, now time.Time) (CatalogSmoke, error) {
	s, e := ValidateCatalogSmoke(raw, expected, now)
	if e != nil || s.Profile != CatalogHTTPProfile {
		return CatalogSmoke{}, domain.ErrDenied
	}
	inv, e := parseCatalog(review, expected.Manifest, controller, expected.Source)
	if e != nil || inv.Spec != expected.Spec {
		return CatalogSmoke{}, domain.ErrStale
	}
	for i, path := range inv.Frontend {
		if s.Checks[i].Proof != inv.Files[path] {
			return CatalogSmoke{}, domain.ErrStale
		}
	}
	return s, nil
}

const CatalogAccessProfile = "catalog.access.v1"

type CatalogRead struct {
	ID     string    `json:"id"`
	Status int       `json:"status"`
	At     time.Time `json:"at"`
}

type CatalogAccess struct {
	Profile  string        `json:"contract"`
	Smoke    string        `json:"smoke_digest"`
	File     string        `json:"file_digest"`
	Checks   []CatalogRead `json:"checks"`
	Finished time.Time     `json:"finished_at"`
}

var catalogReadOrder = [...]string{"owner-session", "other-session", "owner-row", "other-row",
	"anonymous-row", "owner-file", "other-file", "public-file", "owner-row-repeat", "owner-file-repeat"}

var itemUUID = regexp.MustCompile("^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$")

// ValidateCatalogReceiptPair checks both projections together. Only the
// authorized runner sees provider responses and verifies the typed denials.
// This offline check cannot authenticate that runner or grant deployment.
func ValidateCatalogReceiptPair(smoke, direct, review []byte, controller string, expected CatalogBuild, now time.Time) (CatalogSmoke, CatalogAccess, error) {
	web, e := ValidateCatalogReleaseSmoke(smoke, review, controller, expected, now)
	if e != nil {
		return CatalogSmoke{}, CatalogAccess{}, e
	}
	var data CatalogAccess
	if !itemUUID.MatchString(web.SyntheticItem) || len(direct) > 16384 || domain.Strict(direct, &data) != nil ||
		data.Profile != CatalogAccessProfile || data.Smoke != domain.Hash(smoke) || !domain.Digest(data.File) ||
		data.Finished.Before(web.Finished) || data.Finished.After(now) || len(data.Checks) != len(catalogReadOrder) {
		return CatalogSmoke{}, CatalogAccess{}, domain.ErrDenied
	}
	for _, step := range web.Checks {
		if step.ID == "owner-storage-fetch" && step.Proof != data.File {
			return CatalogSmoke{}, CatalogAccess{}, domain.ErrStale
		}
	}
	cursor := web.Finished
	for i, step := range data.Checks {
		ok := step.Status == 200
		switch step.ID {
		case "anonymous-row":
			ok = step.Status == 401 || step.Status == 403
		case "public-file", "other-file":
			ok = step.Status == 400 || step.Status == 403 || step.Status == 404
		}
		if !ok || step.ID != catalogReadOrder[i] || step.At.Before(cursor) || step.At.After(data.Finished) {
			return CatalogSmoke{}, CatalogAccess{}, domain.ErrDenied
		}
		cursor = step.At
	}
	return web, data, nil
}
