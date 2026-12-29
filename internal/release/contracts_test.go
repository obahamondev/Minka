package release

import (
	"github.com/obahamondev/Minka/internal/domain"
	"testing"
	"time"
)

const sha = "431dff1773ff8d991c3494966511c099733a6c0e"

func setup() (Plan, Plan, Evidence, Grant) {
	h := domain.Key("digest")
	a := Artifact{"oci", sha, "run", h, "ecr@" + h, h, h, h, "passed", []Check{{"ci", sha, "passed", h, 1}}}
	profile := Profile{CostMicros: new(int64), CapMicros: new(int64), DestinationHash: domain.Key("stage"), ObservationSeconds: 1, EvidenceAgeSeconds: 60, Project: "sample", Version: "v1", Target: "ecs-fargate", Environment: "staging", Policy: h, BuildProfile: h, Registry: "ecr", Required: []string{"ci"}}
	stage, _ := NewPlan(a, profile, sha)
	profile.Environment = "production"
	profile.Production = true
	profile.DestinationHash = domain.Key("prod")
	prod, _ := NewPlan(a, profile, sha)
	r := Receipt{"ready", stage.Release, "staging", sha, h, stage.Profile.Hash(), "r1", 1}
	v := Evidence{r, sha, h, true, true, true, 2, &Observation{domain.Key(r), domain.Key("monitor"), 1, 2, true}}
	g := Grant{"operator", prod.Release, h, profile.Hash(), "production", h, domain.Key(v), 4}
	return stage, prod, v, g
}
func TestUniqueChecks(t *testing.T) {
	stage, _, _, _ := setup()
	if CheckSet([]string{"ci", "ci"}, sha, stage.Artifact.Checks) == nil {
		t.Fatal("duplicate check collapsed")
	}
}
func TestEvidenceChronology(t *testing.T) {
	stage, _, proof, _ := setup()
	stage.Artifact.Checks[0].At = proof.Receipt.At + 1
	if proof.Valid(stage) {
		t.Fatal("a later check cannot authorize an earlier deployment")
	}
}

func TestExactPromotion(t *testing.T) {
	stage, prod, v, g := setup()
	now := time.Unix(3, 0)
	if e := Authorize(stage, prod, v, g, now); e != nil {
		t.Fatal(e)
	}
	for _, change := range []func(*Plan, *Evidence, *Grant){
		func(p *Plan, _ *Evidence, _ *Grant) { p.Artifact.RegistryRef = "ecr:latest" },
		func(p *Plan, _ *Evidence, _ *Grant) { p.Profile.CostMicros = new(int64(1)) },
		func(p *Plan, _ *Evidence, _ *Grant) { p.Artifact.Source = "18aa8b079a5f5f251788b77a7f87091be63d31f0" },
		func(_ *Plan, v *Evidence, _ *Grant) { v.Smoke = false },
		func(_ *Plan, _ *Evidence, g *Grant) { g.Expires = 3 },
		func(_ *Plan, _ *Evidence, g *Grant) { g.Profile = domain.Key("new") },
	} {
		p, v, g := prod, v, g
		change(&p, &v, &g)
		if Authorize(stage, p, v, g, now) == nil {
			t.Fatal("invalid promotion")
		}
	}
}
