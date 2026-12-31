package awstarget

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch"
	cw "github.com/aws/aws-sdk-go-v2/service/cloudwatch/types"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/release"
)

type series struct {
	points []cw.Datapoint
	last   *cloudwatch.GetMetricStatisticsInput
}

func (s *series) GetMetricStatistics(_ context.Context, req *cloudwatch.GetMetricStatisticsInput, _ ...func(*cloudwatch.Options)) (*cloudwatch.GetMetricStatisticsOutput, error) {
	s.last = req
	return &cloudwatch.GetMetricStatisticsOutput{Datapoints: s.points}, nil
}
func TestHealthWindow(t *testing.T) {
	ctx := t.Context()
	d := release.Destination{Resource: "demo", Account: "000000000000", Region: "us-east-1", ProbeURL: "https://service.invalid/check"}
	h := Health{Account: d.Account, Region: d.Region, Project: "operations"}
	sha := "431dff1773ff8d991c3494966511c099733a6c0e"
	digest := domain.Key("health-check")
	a := release.Artifact{Type: "oci", Source: sha, BuildRun: "test", Digest: digest, RegistryRef: "images@" + digest, BuildProfile: digest, Provenance: digest, SBOM: digest, Scan: "passed", Checks: []release.Check{{ID: "ci", Source: sha, Status: "passed", Proof: digest, At: 1}}}
	p := release.Profile{CostMicros: new(int64), CapMicros: new(int64), ObservationSeconds: 120, EvidenceAgeSeconds: 120, Project: h.Project, Version: "v1", Environment: "staging", Target: "ecs-fargate", Policy: digest, BuildProfile: digest, Required: []string{"ci"}, Registry: "images", DestinationHash: domain.Key(d)}
	plan, e := release.NewPlan(a, p, sha)
	if e != nil {
		t.Fatal(e)
	}
	b := release.Binding{Plan: plan, Destination: d, Revision: "revision"}
	r := release.Receipt{ID: b.Key(), Release: plan.Release, Environment: p.Environment, Source: sha, Digest: digest, Profile: p.Hash(), Revision: b.Revision, At: 60}
	point := func(at int64, v float64) cw.Datapoint {
		return cw.Datapoint{Timestamp: aws.Time(time.Unix(at, 0)), Minimum: aws.Float64(v)}
	}
	s := &series{points: []cw.Datapoint{point(180, 1), point(120, 1)}}
	now := time.Unix(270, 0)
	proof, e := h.read(ctx, b, r, s, now)
	if e != nil || !proof.Healthy || !domain.Digest(proof.Proof) || s.last.StartTime.Unix() != 120 || s.last.EndTime.Unix() != 240 || aws.ToString(s.last.Dimensions[2].Value) != r.ID {
		t.Fatal(e)
	}
	s.points[0] = point(180, 0)
	proof, e = h.read(ctx, b, r, s, now)
	if e != nil || proof.Healthy {
		t.Fatal("failed minute ignored", e)
	}
	s.points[0] = point(120, 1)
	if _, e = h.read(ctx, b, r, s, now); !errors.Is(e, domain.ErrCorrupt) {
		t.Fatal("duplicate bucket", e)
	}
	s.points = s.points[:1]
	if _, e = h.read(ctx, b, r, s, now); !errors.Is(e, domain.ErrWait) {
		t.Fatal("missing sample", e)
	}
	r.Revision = "stale"
	if _, e = h.read(ctx, b, r, s, now); !errors.Is(e, domain.ErrDenied) {
		t.Fatal("wrong revision", e)
	}
}
