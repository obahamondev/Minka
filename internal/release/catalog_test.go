package release

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/catalogwork"
	"github.com/obahamondev/Minka/internal/domain"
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
	b := CatalogBuild{Version: 1, Team: CatalogVercelTeam, Project: CatalogVercelProject, Supabase: CatalogSupabaseRef, Source: strings.Repeat("1", 40), Digest: domain.Key("package"), Spec: domain.Key("spec"), Manifest: domain.Key("inventory"), Run: "123"}
	no := false
	v := CatalogSmoke{CatalogBuild: b, Deployment: "dpl_test", URL: "https://minka-test.vercel.app", Target: "production", State: "READY", TrafficPromoted: &no, Verified: now.Add(-time.Minute), SmokeState: "passed", SyntheticItem: "abc", Finished: now}
	raw, _ := json.Marshal(v)
	if _, err := ValidateCatalogSmoke(raw, b, now); err == nil {
		t.Fatal("accepted no HTTP evidence")
	}
	ids := []string{"frontend", "ready", "owner-list", "anonymous-create", "owner-create", "owner-read", "owner-update", "owner-reload", "other-owner-list", "other-owner-read", "other-owner-update", "anonymous-update", "owner-after-denials", "owner-storage-upload", "owner-storage-fetch", "other-owner-storage", "anonymous-storage"}
	for _, id := range ids {
		status := 200
		if strings.HasPrefix(id, "anonymous-") {
			status = 401
		}
		if strings.HasPrefix(id, "other-owner-") && id != "other-owner-list" {
			status = 404
		}
		v.Checks = append(v.Checks, CatalogHTTPCheck{ID: id, Status: status, Proof: domain.Key("synthetic", id), At: now})
	}
	raw, _ = json.Marshal(v)
	if _, err := ValidateCatalogSmoke(raw, b, now); err != nil {
		t.Fatal("missing structural check", err)
	}
	v.Checks[9].Status = 401
	raw, _ = json.Marshal(v)
	if _, err := ValidateCatalogSmoke(raw, b, now); err == nil {
		t.Fatal("invalid second login counted as isolation")
	}
}

func TestCatalogHTTPReviewBindsAssetsAndPrivateBytes(t *testing.T) {
	base, source := strings.Repeat("a", 40), strings.Repeat("b", 40)
	d := domain.Key("synthetic fixture")
	files := catalogwork.Digests(catalogwork.Infrastructure())
	for _, name := range catalogwork.Paths() {
		if files[name] == "" {
			files[name] = domain.Key("test", name)
		}
	}
	m, e := inventory(base, source, d, d, d, 1, 1, files)
	if e != nil {
		t.Fatal(e)
	}
	review, _ := json.Marshal(m)
	at := time.Now().UTC().Truncate(time.Second)
	build := CatalogBuild{Version: 1, Team: CatalogVercelTeam, Project: CatalogVercelProject, Supabase: CatalogSupabaseRef, Source: source, Digest: d, Spec: d, Manifest: domain.Hash(review), Run: "1"}
	no := false
	v := CatalogSmoke{CatalogBuild: build, Profile: CatalogHTTPProfile, Deployment: "dpl_unit", URL: "https://synthetic.vercel.app", Target: "staging", State: "READY", TrafficPromoted: &no, Verified: at.Add(-time.Minute), SmokeState: "passed", SyntheticItem: "unit", Finished: at}
	// Structural input only. No host, credentials, Actions job or deployment.
	for i, id := range catalogHTTPOrder {
		proof := domain.Key("assertion", id)
		if i < 3 {
			proof = files[m.Frontend[i]]
		}
		if id == "owner-storage-after-denials" {
			proof = domain.Key("assertion", "owner-storage-fetch")
		}
		status := 200
		if strings.HasPrefix(id, "other-owner-") && id != "other-owner-list" {
			status = 403
		}
		if strings.HasPrefix(id, "anonymous-") {
			status = 401
		}
		v.Checks = append(v.Checks, CatalogHTTPCheck{ID: id, Status: status, Proof: proof, At: at})
	}
	raw, _ := json.Marshal(v)
	if _, e := ValidateCatalogReleaseSmoke(raw, review, base, build, at); e != nil {
		t.Fatal(e)
	}
	testDirectAccess(t, v, review, base, build, at)
	if _, e := ValidateCatalogReleaseSmoke(raw, append(review, '\n'), base, build, at); e == nil {
		t.Fatal("unreviewed inventory")
	}
	for name, change := range map[string]func(*CatalogSmoke){
		"profile":              func(v *CatalogSmoke) { v.Profile = "catalog.http.v3" },
		"legacy":               func(v *CatalogSmoke) { v.Profile = "" },
		"unreviewed script":    func(v *CatalogSmoke) { v.Checks[1].Proof = domain.Key("different script") },
		"missing stylesheet":   func(v *CatalogSmoke) { v.Checks = append(v.Checks[:2], v.Checks[3:]...) },
		"reordered checks":     func(v *CatalogSmoke) { v.Checks[7], v.Checks[8] = v.Checks[8], v.Checks[7] },
		"changed bytes":        func(v *CatalogSmoke) { v.Checks[24].Proof = d },
		"invalid second login": func(v *CatalogSmoke) { v.Checks[22].Status = 401 },
		"unprotected upload":   func(v *CatalogSmoke) { v.Checks[23].Status = 201 },
	} {
		var changed CatalogSmoke
		if json.Unmarshal(raw, &changed) != nil {
			t.Fatal("decode")
		}
		change(&changed)
		bad, _ := json.Marshal(changed)
		if _, e = ValidateCatalogReleaseSmoke(bad, review, base, build, at); e == nil {
			t.Error(name)
		}
	}
}

func testDirectAccess(t *testing.T, report CatalogSmoke, review []byte, controller string, build CatalogBuild, now time.Time) {
	t.Helper()
	report.SyntheticItem = "33333333-3333-4333-8333-333333333333"
	web, _ := json.Marshal(report)
	valid := CatalogAccess{Profile: CatalogAccessProfile, Smoke: domain.Hash(web), File: domain.Key("assertion", "owner-storage-fetch"), Finished: now}
	for _, id := range catalogReadOrder {
		status := 200
		switch id {
		case "anonymous-row":
			status = 403
		case "other-file":
			status = 404
		case "public-file":
			status = 400
		}
		valid.Checks = append(valid.Checks, CatalogRead{ID: id, Status: status, At: now})
	}
	check := func(v CatalogAccess) bool {
		b, _ := json.Marshal(v)
		_, _, err := ValidateCatalogReceiptPair(web, b, review, controller, build, now)
		return err == nil
	}
	testStageArchives(t, report, valid, review, controller, build, now)
	if !check(valid) {
		t.Fatal("structural pair rejected")
	}
	for name, mutate := range map[string]func(*CatalogAccess){
		"stale HTTP receipt":     func(v *CatalogAccess) { v.Smoke = domain.Key("other receipt") },
		"wrong bytes":            func(v *CatalogAccess) { v.File = domain.Key("other file") },
		"empty file observation": func(v *CatalogAccess) { v.File = "" },
		"only one session":       func(v *CatalogAccess) { v.Checks[1] = v.Checks[0] },
		"anonymous read":         func(v *CatalogAccess) { v.Checks[4].Status = 200 },
		"public object":          func(v *CatalogAccess) { v.Checks[7].Status = 200 },
		"expired user":           func(v *CatalogAccess) { v.Checks[6].Status = 401 },
		"missing repeat":         func(v *CatalogAccess) { v.Checks = v.Checks[:len(v.Checks)-1] },
		"early observation":      func(v *CatalogAccess) { v.Checks[0].At = now.Add(-time.Second) },
		"future":                 func(v *CatalogAccess) { v.Finished = now.Add(time.Second) },
	} {
		v := valid
		v.Checks = append([]CatalogRead(nil), valid.Checks...)
		mutate(&v)
		if check(v) {
			t.Errorf("accepted %s", name)
		}
	}
}
