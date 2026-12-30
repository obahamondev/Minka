package localrun

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/pilot"
	"github.com/obahamondev/Minka/internal/tracker"
)

func TestOfflineDelivery(t *testing.T) {
	h := func(s string) string { return domain.Hash([]byte(s)) }
	raw := func(s string) string { return strings.TrimPrefix(h(s), "sha256:") }
	sha := strings.Repeat("a", 40)
	d := Ticket{Profile: testProfile, Candidate: &pilot.Candidate{Head: sha}, Package: h("package")}
	d.Doc.TestHash = h("tests")
	receipt := func(cmd string, n int) *pilot.Receipt {
		return &pilot.Receipt{SHA: sha, Passed: n, CommandHash: h(cmd), LogDigest: h("log"), Toolchain: testProfile.Toolchain}
	}
	d.Build = receipt("build", 0)
	d.QA = receipt("qa", 3)
	image := &ValidationImage{Purpose: "acceptance-only", Platform: "linux/arm64", Compile: *receipt("test-c", 0), Tests: d.Doc.TestHash,
		Executable: h("verifier"), Layer: h("layer"), Config: h("config"), Manifest: h("manifest"), Archive: h("archive"), Bytes: 512}
	p, err := delivery(d, nil)
	if err != nil || p.ImageState != "pending" || p.Budget != 0 || p.Authorization || p.Estimate.Compute != "0.000493749000" || p.Estimate.Bill != nil ||
		p.Estimate.Total != nil || p.Check != nil || !domain.Digest(p.CheckTemplate) || p.CI != "" {
		t.Fatal("offline evidence misrepresented", err)
	}
	d.Image = image
	p, err = delivery(d, nil)
	if err != nil || p.ImageState != "unscanned" || p.Check != nil {
		t.Fatal("job inferred")
	}
	zero := 0
	flag := false
	now := time.Unix(1800000000, 0).UTC()
	a := containerCheck{Schema: "minka.validation.ci.v1", Controller: d.Profile.Operator, Run: 55, Attempt: 2, Candidate: sha,
		Tests: image.Tests, Manifest: image.Manifest, Archive: image.Archive, Config: image.Config, Rebuilds: 2, Checks: 3,
		Results: raw("result"), SBOM: raw("inventory"), Scan: scanSummary{Tool: "0.77.0", Database: raw("db"), Updated: now,
			Packages: 1, High: &zero, Other: &zero, Secrets: &zero}, Synthetic: true, Release: &flag}
	valid := func(c containerCheck) bool { return c.valid(d.Profile.Operator, 55, 2, now) }
	if !valid(a) || !a.matches(d) {
		t.Fatal("valid image evidence")
	}
	b := &hostedBundle{Qualification: tracker.SuiteReceipt{SHA: d.Profile.Operator, Run: 55, Attempt: 2}, Task: a}
	p, err = delivery(d, b)
	if err != nil || p.ImageState != "archived_match" || p.Check == nil || p.Authorization || p.Budget != 0 || len(p.Blocks) == 0 {
		t.Fatal("image comparison changed a gate")
	}
	for _, field := range []string{"tests", "manifest", "candidate", "config", "archive"} {
		c := a
		switch field {
		case "tests":
			c.Tests = h("other")
		case "manifest":
			c.Manifest = h("other")
		case "candidate":
			c.Candidate = strings.Repeat("6", 40)
		case "config":
			c.Config = h("other")
		case "archive":
			c.Archive = h("other")
		}
		b.Task = c
		p, err = delivery(d, b)
		if err != nil || p.ImageState != "different_artifact" || p.Check != nil || p.Authorization {
			t.Fatal("cross-artifact", field)
		}
	}
	for _, field := range []string{"controller", "attempt", "run", "release", "counts", "future", "scan", "checks", "unknown", "ledger"} {
		c := a
		bad := 1
		yes := true
		switch field {
		case "controller":
			c.Controller = strings.Repeat("2", 40)
		case "attempt":
			c.Attempt++
		case "run":
			c.Run++
		case "release":
			c.Release = &yes
		case "counts":
			c.Scan.High = nil
		case "future":
			c.Scan.Updated = now.Add(time.Minute)
		case "scan":
			c.Scan.High = &bad
		case "checks":
			c.Checks--
		case "unknown":
			c.Release = nil
		case "ledger":
			c.Synthetic = false
		}
		if valid(c) {
			t.Fatal("invalid hosted proof", field)
		}
	}
	if _, err := archivedChecks(base64.StdEncoding.EncodeToString([]byte("{}")), d.Profile.Operator); err == nil {
		t.Fatal("empty archive")
	}
	d.Image.Tests = h("changed")
	if _, err = delivery(d, nil); err == nil {
		t.Fatal("tampered ticket")
	}
}
