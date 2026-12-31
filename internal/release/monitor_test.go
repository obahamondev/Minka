package release

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
)

func monitor(ctx context.Context, b Binding, r Receipt) (Observation, error) {
	return Observation{Subject: domain.Key(r), Proof: domain.Key("metric samples"), Start: r.At, End: r.At + b.Plan.Profile.ObservationSeconds, Healthy: true}, nil
}
func TestQuoteAndObservation(t *testing.T) {
	stage, prod, v, g := setup()
	for _, mutate := range []func(*Profile){
		func(p *Profile) { p.CostMicros = nil },
		func(p *Profile) { p.CapMicros = nil },
		func(p *Profile) { p.ObservationSeconds = 0 },
		func(p *Profile) { p.DestinationHash = "" },
		func(p *Profile) { p.EvidenceAgeSeconds = -1 },
		func(p *Profile) { p.CapMicros = new(int64(-1)) },
	} {
		p := prod.Profile
		mutate(&p)
		if _, e := NewPlan(prod.Artifact, p, sha); e == nil {
			t.Fatal("incomplete deployment profile")
		}
	}
	for _, mutate := range []func(*Observation){
		func(o *Observation) { o.Healthy = false },
		func(o *Observation) { o.End = o.Start },
		func(o *Observation) { o.Subject = domain.Key("different") },
		func(o *Observation) { o.Proof = "" },
	} {
		o := *v.Monitor
		mutate(&o)
		next := v
		next.Monitor = &o
		grant := g
		grant.Evidence = domain.Key(next)
		if Authorize(stage, prod, next, grant, time.Unix(3, 0)) == nil {
			t.Fatal("invalid monitor accepted")
		}
	}
	g.Expires = 120
	if !errors.Is(Authorize(stage, prod, v, g, time.Unix(65, 0)), domain.ErrStale) {
		t.Fatal("stale observation")
	}
}
func TestRevalidateSmoke(t *testing.T) {
	stage, _, _, _ := setup()
	dest := Destination{Resource: "stage", ProbeURL: "https://health.invalid/status"}
	stage.Profile.DestinationHash = domain.Key(dest)
	binding := Binding{stage, dest, "r1"}
	d := &fakeDriver{rev: "r1"}
	b := &Broker{Driver: d, Targets: map[string]Binding{binding.Key(): binding}, Monitor: monitor}
	ctx := t.Context()
	receipt, e := b.Inspect(ctx, binding.Key())
	if e != nil {
		t.Fatal(e)
	}
	receipt.At -= 5
	for _, tc := range []struct {
		body string
		want bool
	}{
		{`"healthy":true,"ready":true,"smoke":true`, true},
		{`"healthy":false,"healthy":true,"ready":true,"smoke":true`, false},
		{`"ready":true,"healthy":true`, false},
		{`"healthy":true,"ready":true,"smoke":false`, false},
	} {
		b.Transport = round(func(r *http.Request) (*http.Response, error) {
			if r.Header.Get("Cache-Control") == "" || r.Method != "GET" {
				t.Fatal("cached probe")
			}
			data := fmt.Sprintf(`{"source":%q,"digest":%q,%s}`, sha, stage.Artifact.Digest, tc.body)
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(data))}, nil
		})
		result, e := b.Verify(ctx, receipt)
		if (e == nil && result.Valid(stage)) != tc.want {
			t.Fatal(tc.body, e)
		}
	}
	d.rev = "r2"
	if _, e = b.Verify(ctx, receipt); !errors.Is(e, domain.ErrUnknown) {
		t.Fatal("revision changed", e)
	}
}
