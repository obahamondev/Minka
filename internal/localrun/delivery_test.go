package localrun

import (
	"encoding/base64"
	"encoding/json"
	"slices"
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
	checkServiceMatch(t, d, a, now)
	d.Image.Tests = h("changed")
	if _, err = delivery(d, nil); err == nil {
		t.Fatal("tampered ticket")
	}
}

func checkServiceMatch(t *testing.T, d Ticket, qa containerCheck, completed time.Time) {
	t.Helper()
	h := func(s string) string { return domain.Hash([]byte(s)) }
	raw := func(s string) string { return strings.TrimPrefix(h(s), "sha256:") }
	mat := pilot.ServiceMaterial{CandidateSource: h("src"), Source: h("adapter"), Handler: h("handler"), Path: "/pulse"}
	d.Candidate.Files = map[string]string{"main.go": mat.CandidateSource}
	d.Doc.Draft.Path = mat.Path
	cmd := d.Image.Compile
	cmd.CommandHash = h("build service")
	d.Service = &ServiceImage{OCIImage: OCIImage{Purpose: "http-service", Platform: "linux/arm64", Compile: cmd, Tests: qa.Tests,
		Executable: h("exe"), Layer: h("net layer"), Config: h("net config"), Manifest: h("net manifest"), Archive: h("net archive"), Bytes: 1024}, Material: mat}
	if !d.Service.bound(d) {
		t.Fatal("service not linked")
	}
	s := qa
	s.Schema = "minka.service.ci.v1"
	s.Config, s.Manifest, s.Archive = d.Service.Config, d.Service.Manifest, d.Service.Archive
	s.SBOM = raw("service inventory")
	s.Results = raw("GET /pulse 200\nPOST /pulse 405\nGET /pulse/missing 404\n")
	zero := 0
	proof := &serviceCheck{containerCheck: s, Material: mat, Executable: d.Service.Executable, Probe: raw("probe"), Network: "none", Healthy: true, HTTP: []int{200, 405, 404}, Stopped: true, Exit: &zero}
	var decoded serviceCheck
	data, err := json.Marshal(proof)
	if err != nil || domain.Strict(data, &decoded) != nil || !decoded.valid(qa, completed) || !decoded.matches(d) {
		t.Fatal("service round trip", err)
	}
	b := hostedBundle{Task: qa, Service: proof, Qualification: tracker.SuiteReceipt{SHA: d.Profile.Operator, Run: qa.Run, Attempt: qa.Attempt}}
	out, err := delivery(d, &b)
	if err != nil || out.ServiceState != "archived_match" || out.Check == nil || out.Service == nil || out.Authorization || out.Budget != 0 ||
		slices.Contains(out.Blocks, "service_image") || !slices.Contains(out.Blocks, "previous_healthy_digest") || !slices.Contains(out.Blocks, "current_scan") {
		t.Fatal("offline service promoted or omitted")
	}
	for _, mutate := range []func(*serviceCheck){
		func(p *serviceCheck) { p.Schema = qa.Schema },
		func(p *serviceCheck) { p.Network = "bridge" },
		func(p *serviceCheck) { p.Stopped = false },
		func(p *serviceCheck) { p.Healthy = false },
		func(p *serviceCheck) { p.Exit = nil },
		func(p *serviceCheck) { p.HTTP = []int{200, 404, 405} },
		func(p *serviceCheck) { p.HTTP = append(p.HTTP, 200) },
		func(p *serviceCheck) { p.Probe = "" },
		func(p *serviceCheck) { p.Archive = qa.Archive },
		func(p *serviceCheck) { p.Material.Path = "/other" },
		func(p *serviceCheck) { p.SBOM = qa.SBOM },
		func(p *serviceCheck) { p.Manifest = qa.Manifest },
		func(p *serviceCheck) { p.Run++ },
		func(p *serviceCheck) { p.Attempt++ },
		func(p *serviceCheck) { p.Scan.Database = raw("substitute") },
		func(p *serviceCheck) { p.Results = raw("other checks") },
		func(p *serviceCheck) { p.Release = nil },
	} {
		other := *proof
		mutate(&other)
		if other.valid(qa, completed) {
			t.Fatal("incomplete or divergent service job")
		}
	}
	for _, mutate := range []func(*serviceCheck){
		func(p *serviceCheck) { p.Candidate = strings.Repeat("1", 40) },
		func(p *serviceCheck) { p.Config = h("another config") },
		func(p *serviceCheck) { p.Material.Handler = h("another handler") },
		func(p *serviceCheck) { p.Material.Source = h("another adapter") },
		func(p *serviceCheck) { p.Executable = h("other binary") },
		func(p *serviceCheck) { p.Archive = h("other archive") },
	} {
		other := *proof
		mutate(&other)
		b.Service = &other
		out, err = delivery(d, &b)
		if err != nil || out.ServiceState != "different_artifact" || out.Service != nil || out.Check == nil || out.Authorization {
			t.Fatal("service inherited unrelated QA evidence")
		}
	}
	d.Service.Manifest = d.Image.Manifest
	if _, err = delivery(d, nil); err == nil {
		t.Fatal("served QA instead of HTTP service")
	}
}
