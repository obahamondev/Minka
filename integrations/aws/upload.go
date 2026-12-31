package awstarget

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	et "github.com/aws/aws-sdk-go-v2/service/ecr/types"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/release"
)

// A protected workflow must supply the original CycloneDX and a scanner
// attestation over these exact facts. The normalized historical inventory
// alone is intentionally insufficient.
type ScanFacts struct {
	Target, Archive, Executable, SBOM, Scanner, Database, Report, Tests string
	Scanned, Expires                                                    int64
	HighCritical, Secrets, LowMedium                                    int
	ScannerArchive, DatabaseMetadata, CorroboratedDB                    string
	Smoke                                                               SmokeContract
	Passed                                                              bool
}

func (s ScanFacts) Subject() string { return domain.Key("minka.service.scan.v1", s) }
func (s ScanFacts) check(b *serviceBytes, sbom []byte, a release.Artifact, r WriteReview) error {
	f := b.facts
	if !s.Smoke.valid() || s.Smoke.Path != f.Path || s.Smoke.Tests != f.Tests || f.Archive == LabArchive || f.Manifest == LabManifest || s.Target != f.Manifest || s.Archive != f.Archive || s.Executable != f.Executable ||
		s.Tests != f.Tests || s.SBOM != domain.Hash(sbom) || s.SBOM != a.SBOM || s.HighCritical != 0 || s.Secrets != 0 ||
		!s.Passed || !domain.Digest(s.Scanner) || !domain.Digest(s.Database) || !domain.Digest(s.Report) || r.Scan != s.Subject() ||
		s.Scanned < 1 || s.Scanned > r.ApprovedAt || s.Expires <= s.Scanned || s.Expires-s.Scanned > 86400 || s.Expires != r.ScanExpires {
		return domain.ErrDenied
	}
	return nil
}

// The rollout must inherit the same scoped reservation and reviewed
// infrastructure. A separate operation and decision still protect ECS.
func (g DeliveryConsent) releaseScope() string {
	r, w := g.Review, g.Identity
	return domain.Key("minka.release-scope.v1", r.Ticket, w.Revision, w.Controller, w.TicketExpires, r.Design, r.CheckDigest,
		r.Template, r.AccountDiff, r.IAMEvidence, r.NetworkEvidence, r.Scan, r.ScanExpires, r.Watchdog, r.Cleanup, r.StopBy, r.PeakTasks,
		r.CostMicros, r.LimitMicros, r.Quote, r.QuoteExpires, w.SpendHold, w.SBOM, r.Intent.Account, r.Intent.Region)
}

type ServicePublication struct {
	Registry  Registry
	Grant     DeliveryConsent
	Custodian ReleaseCustodian
	Scan      ScanFacts
	Evidence  ScanEvidence `json:"-"`
}
type PublicationReceipt struct {
	Operation, Subject, Archive, Manifest, Source, Registry, Scope, Readback string
	LowMedium                                                                int
	Smoke                                                                    SmokeContract
}

func (s ServicePublication) prepare(raw, sbom []byte) (Registry, *serviceBytes, gate, error) {
	failed := func(e error) (Registry, *serviceBytes, gate, error) { return Registry{}, nil, gate{}, e }
	r := s.Registry
	if r.Fence != nil || r.Repository != "minka-test-service" || r.validate(r.Operation) != nil ||
		len(r.Required) != 2 || !slices.Contains(r.Required, "build") || !slices.Contains(r.Required, "qa") ||
		len(r.Expected.Checks) != 2 || r.Expected.Checks[0].Proof == r.Expected.Checks[1].Proof {
		return failed(domain.ErrDenied)
	}
	for _, check := range r.Expected.Checks {
		if check.At > s.Scan.Scanned {
			return failed(domain.ErrStale)
		}
	}
	b, err := openService(raw, s.Scan.Archive)
	if err != nil {
		return failed(err)
	}
	if b.facts.Manifest != r.Expected.Digest || !bytes.Equal(b.manifest, r.Manifest) || b.facts.Candidate != r.FinalSHA ||
		s.Grant.Identity.SBOM != r.Expected.SBOM {
		return failed(domain.ErrStale)
	}
	if err := s.Scan.check(b, sbom, r.Expected, s.Grant.Review); err != nil {
		return failed(err)
	}
	if err := s.Evidence.check(s.Scan, b.facts, sbom); err != nil {
		return failed(err)
	}
	r.Manifest = b.manifest
	r.Required = slices.Clone(r.Required)
	r.Expected.Checks = slices.Clone(r.Expected.Checks)
	g := gate{s.Custodian, s.Grant, publishBundle, r.intent(), nil, domain.Key(b.facts)}
	return r, b, g, nil
}

func singleRequest(o *ecr.Options) { o.RetryMaxAttempts = 1 }
func (r Registry) available(ctx context.Context, digest string, n int64) (bool, error) {
	x, err := r.Client.BatchCheckLayerAvailability(ctx, &ecr.BatchCheckLayerAvailabilityInput{RegistryId: &r.Account, RepositoryName: &r.Repository, LayerDigests: []string{digest}}, singleRequest)
	if err != nil || x == nil || len(x.Failures) != 0 || len(x.Layers) != 1 {
		return false, domain.ErrUnknown
	}
	l := x.Layers[0]
	if aws.ToString(l.LayerDigest) != digest {
		return false, domain.ErrStale
	}
	switch l.LayerAvailability {
	case et.LayerAvailabilityAvailable:
		if aws.ToInt64(l.LayerSize) != n {
			return false, domain.ErrStale
		}
		return true, nil
	case et.LayerAvailabilityUnavailable:
		if aws.ToInt64(l.LayerSize) != 0 {
			return false, domain.ErrUnknown
		}
		return false, nil
	default:
		return false, domain.ErrUnknown
	}
}

var uploadID = regexp.MustCompile("^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$")

func (r Registry) stageBlob(ctx context.Context, g gate, kind string, raw []byte) error {
	digest := domain.Hash(raw)
	n := int64(len(raw))
	if ok, e := r.available(ctx, digest, n); ok || e != nil {
		return e
	}
	// No writes after a competing tag, a changed repository or a revoked grant.
	if _, err := r.read(ctx, r.Operation); !errors.Is(err, errNoTag) {
		if err == nil {
			return domain.ErrConflict
		}
		return err
	}
	if err := g.step(ctx, "init-"+kind, digest); err != nil {
		return err
	}
	session, err := r.Client.InitiateLayerUpload(ctx, &ecr.InitiateLayerUploadInput{RegistryId: &r.Account, RepositoryName: &r.Repository}, singleRequest)
	if err != nil || session == nil || !uploadID.MatchString(aws.ToString(session.UploadId)) {
		return domain.ErrUnknown
	}
	size := aws.ToInt64(session.PartSize)
	if size < 5<<20 || size > 20<<20 {
		return domain.ErrUnknown
	}
	for start := int64(0); start < n; start += size {
		last := min(start+size, n) - 1
		part := raw[start : last+1]
		// Record a digest of the SDK session and the range, never an upload ID.
		proof := domain.Key(aws.ToString(session.UploadId), digest, start, last, domain.Hash(part))
		if err := g.step(ctx, fmt.Sprintf("part-%s-%d", kind, start/size), proof); err != nil {
			return err
		}
		a, err := r.Client.UploadLayerPart(ctx, &ecr.UploadLayerPartInput{
			RegistryId: &r.Account, RepositoryName: &r.Repository, UploadId: session.UploadId,
			PartFirstByte: aws.Int64(start), PartLastByte: aws.Int64(last), LayerPartBlob: part}, singleRequest)
		if err != nil || a == nil || a.LastByteReceived == nil || *a.LastByteReceived != last || aws.ToString(a.UploadId) != *session.UploadId ||
			aws.ToString(a.RegistryId) != r.Account || aws.ToString(a.RepositoryName) != r.Repository {
			return domain.ErrUnknown
		}
	}
	if err := g.step(ctx, "complete-"+kind, domain.Key(digest, *session.UploadId)); err != nil {
		return err
	}
	a, err := r.Client.CompleteLayerUpload(ctx, &ecr.CompleteLayerUploadInput{RegistryId: &r.Account, RepositoryName: &r.Repository,
		UploadId: session.UploadId, LayerDigests: []string{digest}}, singleRequest)
	if err == nil && (a == nil || aws.ToString(a.UploadId) != *session.UploadId || aws.ToString(a.LayerDigest) != digest ||
		aws.ToString(a.RegistryId) != r.Account || aws.ToString(a.RepositoryName) != r.Repository) {
		return domain.ErrStale
	}
	// Complete may have succeeded even when the reply was lost. Read once.
	if ok, e := r.available(ctx, digest, n); e != nil || !ok {
		return domain.ErrUnknown
	}
	return nil
}

// Publish hands exactly two blobs to the SDK, then uses the existing immutable
// manifest fence. No build, re-tag, Docker socket or registry password. All
// calls are conditional on an independent, installed authority. This adapter
// is not connected to the desktop, template, operator CLI or any workflow.
func (s ServicePublication) Publish(ctx context.Context, raw, sbom []byte) (PublicationReceipt, error) {
	var zero PublicationReceipt
	r, b, g, e := s.prepare(raw, sbom)
	if e != nil {
		return zero, e
	}
	if err := g.current(ctx); err != nil {
		return zero, err
	}
	ctx, cancel := g.deadline(ctx)
	defer cancel()
	opt := r.Client.Options()
	if opt.BaseEndpoint != nil || opt.EndpointResolver != nil {
		return zero, domain.ErrDenied
	}
	if err := g.confirmPrincipal(ctx, opt.Region, opt.Credentials, opt.HTTPClient); err != nil {
		return zero, err
	}
	i, e := r.PlanPublish(ctx, r.Operation)
	if e != nil {
		return zero, e
	}
	subject := s.Grant.subject(publishBundle)
	if i != nil {
		if *i != g.intent {
			return zero, domain.ErrStale
		}
		if e = g.step(ctx, "reserve", s.Scan.Subject()); e != nil {
			return zero, e
		}
		for index, kind := range []string{"config", "layer"} {
			if e = r.stageBlob(ctx, g, kind, b.blobs[index]); e != nil {
				return zero, e
			}
		}
		r.Fence = g.fence()
		if _, e = r.Publish(ctx, r.Expected, r.Operation); e != nil {
			return zero, e
		}
	}
	// Reconciliation does not invent an approval for an existing tag.
	if e = s.Custodian.bound(ctx, r.Operation, subject); e != nil {
		return zero, e
	}
	if e = s.Custodian.recorded(ctx, r.Operation, subject, g.intent.Action, domain.Key(g.intent.Subject(), g.grant.Review.Decision)); e != nil {
		return zero, e
	}
	if _, e = r.Lookup(ctx, r.Operation); e != nil {
		return zero, e
	}
	result := PublicationReceipt{Operation: r.Operation, Subject: subject, Archive: b.facts.Archive, Manifest: b.facts.Manifest, Source: r.FinalSHA, Registry: r.URI, Scope: s.Grant.releaseScope(), Smoke: s.Scan.Smoke, LowMedium: s.Scan.LowMedium}
	result.Readback = domain.Key("minka.ecr.readback.v1", result, r.Expected)
	e = s.Custodian.finish(ctx, r.Operation, subject, "registry-verified", result.Readback)
	if e != nil {
		return zero, e
	}
	return result, nil
}
