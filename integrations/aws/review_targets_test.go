package awstarget

import (
	"context"
	"crypto/ed25519"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
)

func unsigned(g DeliveryConsent) DeliveryConsent {
	g.HumanSignature = nil
	g.AttestorSignature = nil
	return g
}

func TestReviewTargets(t *testing.T) {
	x := makePublish(t, 0)
	p := x.publisher
	g := unsigned(p.Grant)
	p.Grant = g
	// Drafting the action needs neither a journal write nor a provider call.
	p.Custodian.Live = func(context.Context, LeaseCheck) error {
		t.Fatal("lease requested during draft")
		return domain.ErrDenied
	}
	facts, e := InspectService(x.raw, g.Identity.Artifact)
	if e == nil || facts != (ServiceFacts{}) {
		t.Fatal("accepted a proof digest as the byte pin")
	}
	facts, e = InspectService(x.raw, p.Scan.Archive)
	if e != nil || domain.Key(facts) != g.Identity.Service {
		t.Fatal("inspection", e)
	}
	req, e := p.ReviewTargets(x.raw, x.sbom)
	if e != nil || req.Intent.Digest != facts.Manifest || req.Reviewer == req.Requester || req.Human == req.Witness || req.CostMicros <= 0 || req.StopBy <= req.Expires {
		t.Fatal("bad review", e)
	}
	if len(x.mr.attempts) != 0 || p.Grant.HumanSignature != nil {
		t.Fatal("draft had side effects")
	}
	var count int
	if e := p.Custodian.DB.QueryRow("select count(*) from minka_delivery_v1").Scan(&count); e != nil || count != 0 {
		t.Fatal("reserved on review", e)
	}
	p.Custodian.Live = x.publisher.Custodian.Live
	if _, e := p.Publish(t.Context(), x.raw, x.sbom); e == nil || len(x.mr.attempts) != 0 {
		t.Fatal("review alone wrote")
	}
	p.Grant.HumanSignature = ed25519.Sign(x.w.who, []byte(req.Human))
	p.Grant.AttestorSignature = ed25519.Sign(x.w.inspector, []byte(req.Witness))
	if _, e := p.Publish(t.Context(), x.raw, x.sbom); e != nil {
		t.Fatal("scoped test signatures", e)
	}
	// This is a different fixture with its own one-use publication.
	y, m, s, h := sampleStaging(t)
	h = unsigned(h)
	deploy, e := s.ReviewTargets(t.Context(), h)
	if e != nil || deploy.Human == req.Human || deploy.Witness == req.Witness || deploy.Role == req.Role || deploy.Purpose == req.Purpose || deploy.Intent.PreviousDigest != m.old.Plan.Artifact.Digest || m.updates != 0 {
		t.Fatal("invalid stage request", e)
	}
	h.HumanSignature = ed25519.Sign(y.w.who, []byte(req.Human))
	h.AttestorSignature = ed25519.Sign(y.w.inspector, []byte(req.Witness))
	if e := s.Begin(t.Context(), h); e == nil || m.updates != 0 {
		t.Fatal("reused ECR consent")
	}
	h.HumanSignature = ed25519.Sign(y.w.who, []byte(deploy.Human))
	h.AttestorSignature = ed25519.Sign(y.w.inspector, []byte(deploy.Witness))
	if e := s.Begin(t.Context(), h); e != nil || m.updates != 1 {
		t.Fatal("stage consent", e)
	}
	t.Log("unsigned projection did not reserve or write; separate reviewed scopes verified with disposable test keys")
}

func TestReviewDenials(t *testing.T) {
	x := makePublish(t, 0)
	for _, reason := range []string{"same-actor", "wrong-version", "unknown-cost", "expired", "missing-decision", "bad-subject", "already-signed", "untrusted-account", "wrong-issuer", "wrong-target", "probe-path", "missing-checks", "altered-sbom"} {
		t.Run(reason, func(t *testing.T) {
			s := x.publisher
			s.Grant = unsigned(s.Grant)
			sbom := x.sbom
			g := &s.Grant
			switch reason {
			case "same-actor":
				g.Review.RequestedBy = g.Review.ApprovedBy
			case "wrong-version":
				g.Identity.Revision = 0
			case "unknown-cost":
				g.Review.CostMicros = nil
			case "expired":
				g.Review.Expires = time.Now().Unix()
			case "missing-decision":
				g.Review.Decision = ""
			case "bad-subject":
				g.Review.Design = domain.Key("other")
			case "already-signed":
				g.HumanSignature = []byte("not draft")
			case "untrusted-account":
				s.Custodian.Account = "999999999999"
			case "wrong-issuer":
				g.Identity.Issuer = "https://example.invalid"
			case "wrong-target":
				g.Review.Intent.Resource = "different"
			case "probe-path":
				s.Scan.Smoke.Path = "/admin"
				g.Identity.Scan = s.Scan.Subject()
				g.Review.Scan = g.Identity.Scan
			case "missing-checks":
				s.Registry.Expected.Checks = nil
			case "altered-sbom":
				sbom = append([]byte(" "), sbom...)
			}
			if reason != "bad-subject" && reason != "missing-decision" {
				g.Review.Decision = g.Review.Subject()
			}
			if v, err := s.ReviewTargets(x.raw, sbom); err == nil || v != (ReviewTargets{}) {
				t.Fatal("invalid signing target")
			}
		})
	}
	if len(x.mr.attempts) != 0 {
		t.Fatal("remote side effect")
	}
}
