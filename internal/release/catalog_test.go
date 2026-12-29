package release

import (
	"context"
	"encoding/json"
	"github.com/obahamondev/Minka/internal/domain"
	"strings"
	"testing"
	"time"
)

func TestCatalogImportRequiresExactReviewAndTrustedCI(t *testing.T) {
	d := domain.Hash([]byte("artifact"))
	approved := CatalogApproval{Source: strings.Repeat("1", 40), Manifest: d, Spec: d, Run: "123", BuildProfile: d}
	b := CatalogBuild{Version: 1, Source: approved.Source, Manifest: d, Digest: d, Run: approved.Run, Team: CatalogVercelTeam, Project: CatalogVercelProject, Supabase: CatalogSupabaseRef, Spec: d}
	raw, _ := json.Marshal(b)
	checks := []Check{{ID: "catalog-source", Source: b.Source, Status: "passed", Proof: d, At: 1}, {ID: "catalog-go-ci", Source: b.Source, Status: "passed", Proof: d, At: 1}, {ID: "catalog-vercel-build", Source: b.Source, Status: "passed", Proof: d, At: 1}}
	verify := func(context.Context, CatalogBuild, []byte) error { return nil }
	if _, err := ImportCatalogBuild(context.Background(), raw, approved, checks, verify); err != nil {
		t.Fatal(err)
	}
	if _, err := ImportCatalogBuild(context.Background(), raw, approved, checks, nil); err == nil {
		t.Fatal("accepted without provenance verifier")
	}
	if _, err := ImportCatalogBuild(context.Background(), raw, approved, checks[:2], verify); err == nil {
		t.Fatal("accepted missing CI check")
	}
	b.Project = "another-project"
	raw, _ = json.Marshal(b)
	if _, err := ImportCatalogBuild(context.Background(), raw, approved, checks, verify); err == nil {
		t.Fatal("accepted unrelated project")
	}
}
func TestCatalogSmokeRequiresFullIndependentCheckSet(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	b := CatalogBuild{Version: 1, Team: CatalogVercelTeam, Project: CatalogVercelProject, Supabase: CatalogSupabaseRef, Source: strings.Repeat("1", 40)}
	no := false
	v := CatalogSmoke{CatalogBuild: b, Deployment: "dpl_test", URL: "https://minka-test.vercel.app", Target: "production", State: "READY", TrafficPromoted: &no, Verified: now.Add(-time.Minute), SmokeState: "passed", SyntheticItem: "abc", Finished: now}
	raw, _ := json.Marshal(v)
	if _, err := ValidateCatalogSmoke(raw, b, now); err == nil {
		t.Fatal("accepted no HTTP evidence")
	}
}
