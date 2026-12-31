package awstarget

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"io"
	"net/http"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/release"
)

// SmokeContract is covered by the independent scan + QA attestation and
// bound into the publication receipt. The result contains no response bodies.
type SmokeContract struct{ Path, ReadyBody, Tests string }

func (s SmokeContract) valid() bool {
	return pulseRoute.MatchString(s.Path) && domain.Digest(s.Tests) && domain.Digest(s.ReadyBody) && s.ReadyBody != domain.Hash(nil)
}

type HTTPCheck struct {
	Method, Path string
	Status       int
	Body         string
}
type ProbeReport struct {
	Binding, Manifest, Revision, Source, Contract, Challenge string
	ObservedAt                                               int64
	Checks                                                   [3]HTTPCheck
}

func (p ProbeReport) Subject() string { return domain.Key("minka.private-smoke.v1", p) }

// ObserveRoutes is for a separate observer in the reviewed network. The
// transport maps a fixed logical origin to its approved private target. No
// URL, credential, proxy, redirect, public DNS or default HTTP client is
// inherited from a ticket. The publisher never supplies this transport.
func ObserveRoutes(ctx context.Context, b release.Binding, s SmokeContract, challenge string, route http.RoundTripper) (ProbeReport, error) {
	var zero ProbeReport
	if !domain.Digest(challenge) || ctx.Err() != nil || !b.Valid() || !s.valid() || route == nil || b.Plan.Profile.Target != "ecs-fargate" || b.Plan.Profile.Environment != "staging" ||
		b.Destination.Region != "us-east-1" || b.Destination.Slot != "minka-test" || b.Destination.Container != "service" || b.Destination.Resource != ecsPrefix(b.Destination)+"service/minka-test/minka-test-service" {
		return zero, domain.ErrDenied
	}
	ctx, stop := context.WithTimeout(ctx, 6*time.Second)
	defer stop()
	expected := s.expected()
	for _, want := range expected {
		if ctx.Err() != nil {
			return zero, ctx.Err()
		}
		attempt, cancel := context.WithTimeout(ctx, 2*time.Second)
		req, err := http.NewRequestWithContext(attempt, want.Method, "https://minka-test.invalid"+want.Path, nil)
		if err != nil {
			cancel()
			return zero, domain.ErrDenied
		}
		req.Header.Set("Cache-Control", "no-store")
		response, e := route.RoundTrip(req)
		if e != nil || response == nil || response.Body == nil {
			if response != nil && response.Body != nil {
				response.Body.Close()
			}
			cancel()
			return zero, domain.ErrUnknown
		}
		body, e := io.ReadAll(io.LimitReader(response.Body, 1025))
		closeErr := response.Body.Close()
		timedOut := attempt.Err() != nil
		cancel()
		if e != nil || closeErr != nil || timedOut || len(body) > 1024 {
			return zero, domain.ErrUnknown
		}
		h := response.Header
		if response.StatusCode != want.Status || domain.Hash(body) != want.Body || len(h.Values("Set-Cookie")) > 0 || len(h.Values("Location")) > 0 || len(h.Values("Content-Encoding")) > 0 ||
			(want.Status == 200 && (h.Get("Content-Type") != "application/json" || h.Get("Cache-Control") != "no-store" || len(h.Values("Content-Type")) != 1 || len(h.Values("Cache-Control")) != 1)) ||
			(want.Status == 405 && (h.Get("Allow") != "GET" || len(h.Values("Allow")) != 1)) {
			return zero, domain.ErrStale
		}
	}
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	return ProbeReport{b.Key(), b.Plan.Artifact.Digest, b.Revision, b.Plan.Artifact.Source, domain.Key(s), challenge, time.Now().Unix(), expected}, nil
}

func (s SmokeContract) expected() [3]HTTPCheck {
	return [3]HTTPCheck{{"GET", s.Path, 200, s.ReadyBody}, {"POST", s.Path, 405, domain.Hash(nil)}, {"GET", s.Path + "/missing", 404, domain.Hash([]byte("404 page not found\n"))}}
}

type IndependentProbe struct {
	Key  ed25519.PublicKey
	Read func(context.Context, string, string) (ProbeReport, []byte, error)
}

func (s StagingUpdate) independent(ctx context.Context, b release.Binding, spec SmokeContract, after int64) (string, error) {
	p := s.Independent
	if len(p.Key) != ed25519.PublicKeySize || p.Read == nil || !spec.valid() || bytes.Equal(p.Key, s.Custodian.ReviewerKey) || bytes.Equal(p.Key, s.Custodian.AttestorKey) {
		return "", domain.ErrDenied
	}
	var nonce [32]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return "", domain.ErrUnknown
	}
	challenge := domain.Key("minka.smoke.challenge.v1", s.binding(), b.Key(), nonce)
	ctx, cancel := context.WithTimeout(ctx, 7*time.Second)
	defer cancel()
	r, sig, err := p.Read(ctx, b.Key(), challenge)
	if err != nil || ctx.Err() != nil {
		return "", domain.ErrUnknown
	}
	now := time.Now().Unix()
	if r.ObservedAt < after || r.ObservedAt > now || now-r.ObservedAt > b.Plan.Profile.EvidenceAgeSeconds {
		return "", domain.ErrWait
	}
	if !ed25519.Verify(p.Key, []byte(r.Subject()), sig) || r.Challenge != challenge || r.Binding != b.Key() || r.Revision != b.Revision || r.Manifest != b.Plan.Artifact.Digest ||
		r.Source != b.Plan.Artifact.Source || r.Contract != domain.Key(spec) || r.Checks != spec.expected() {
		return "", domain.ErrStale
	}
	return r.Subject(), nil
}
