package release

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/obahamondev/Minka/internal/catalogcheck"
	"github.com/obahamondev/Minka/internal/catalogwork"
	"github.com/obahamondev/Minka/internal/domain"
)

func TestCatalogReviewInventory(t *testing.T) {
	base, source := strings.Repeat("a", 40), strings.Repeat("b", 40)
	files := catalogwork.Digests(catalogwork.Infrastructure())
	for _, p := range catalogwork.Paths() {
		if files[p] == "" {
			files[p] = domain.Key("unit-test", p)
		}
	}
	// Shape test only. No hosted observation exists for this inventory.
	d := domain.Key("unverified")
	m, e := inventory(base, source, d, d, d, 1, 1, files)
	if e != nil {
		t.Fatal(e)
	}
	raw, _ := json.Marshal(m)
	decoded, e := parseCatalog(raw, domain.Hash(raw), base, source)
	if e != nil || len(decoded.Files) != 11 || len(decoded.Storage) != 1 || len(decoded.Migrations) != 1 {
		t.Fatalf("shape: %v", e)
	}
	if _, e = ReviewCatalogSource(base, d, d, m.Candidate, files, catalogcheck.Evidence{}); e == nil {
		t.Fatal("missing CI")
	}
	if _, e = parseCatalog(raw, domain.Hash(raw), source, base); e == nil {
		t.Fatal("reversed source")
	}
	for _, mutate := range []func(*CatalogManifest){
		func(v *CatalogManifest) { v.Project = "other" }, func(v *CatalogManifest) { v.Storage = v.Migrations }, func(v *CatalogManifest) { v.Files["go.mod"] = d },
		func(v *CatalogManifest) { v.Files["extra"] = d }, func(v *CatalogManifest) { v.Files["catalog.go"] = d }, func(v *CatalogManifest) { v.Root = "pilots/OTHER" }, func(v *CatalogManifest) { v.Run = 0 },
	} {
		var v CatalogManifest
		if json.Unmarshal(raw, &v) != nil {
			t.Fatal("input")
		}
		mutate(&v)
		changed, _ := json.Marshal(v)
		if _, e = parseCatalog(changed, domain.Hash(changed), base, source); e == nil {
			t.Fatal("accepted altered inventory")
		}
	}
}
