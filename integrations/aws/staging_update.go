package awstarget

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecs"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/release"
)

// StagingUpdate is restricted to replacing an existing, previously observed
// Minka TEST service. A first launch cannot use this path.
type StagingUpdate struct {
	Service, Previous          release.Binding
	KnownGood                  release.Evidence
	Registry, PreviousRegistry Registry
	Published                  PublicationReceipt
	ECS                        *ecs.Client
	Custodian                  ReleaseCustodian
	PreviousSmoke              SmokeContract
	Independent                IndependentProbe
	Probe                      http.RoundTripper
	Monitor                    func(context.Context, release.Binding, release.Receipt) (release.Observation, error)
}

func (s StagingUpdate) binding() string {
	return domain.Key("minka.ecs.staging.v1", s.Service, s.Previous, s.PreviousRegistry.Operation, s.KnownGood, s.Published, s.PreviousSmoke, []byte(s.Independent.Key))
}

func (s StagingUpdate) driver(prior bool) Targets {
	d := s.Service.Destination
	reg := s.Registry
	if prior {
		reg = s.PreviousRegistry
	}
	return Targets{ECS: s.ECS, ServiceRegistry: &reg, Account: d.Account, Region: d.Region}
}

func (s StagingUpdate) observer(prior bool) *release.Broker {
	b := s.Service
	if prior {
		b = s.Previous
	}
	return &release.Broker{Driver: s.driver(prior), Targets: map[string]release.Binding{b.Key(): b}, Monitor: s.Monitor, Transport: s.Probe}
}

func (s StagingUpdate) ready(ctx context.Context) error {
	b, old, pub := s.Service, s.Previous, s.Published
	p, d := b.Plan.Profile, b.Destination
	if !pub.Smoke.valid() || !s.PreviousSmoke.valid() || p.Target != "ecs-fargate" || p.Environment != "staging" || !p.PermitRollback || !p.SchemaCompatible || !s.driver(false).allows(b) ||
		!s.driver(true).allows(old) || d != old.Destination || p.Hash() != old.Plan.Profile.Hash() || s.Probe == nil || s.Monitor == nil ||
		d.Region != "us-east-1" || d.Slot != "minka-test" || d.Container != "service" || d.Resource != ecsPrefix(d)+"service/minka-test/minka-test-service" ||
		!strings.HasPrefix(b.Revision, ecsPrefix(d)+"task-definition/minka-review-service:") ||
		!strings.HasPrefix(old.Revision, ecsPrefix(d)+"task-definition/minka-review-service:") || old.Revision == b.Revision ||
		old.Plan.Artifact.Digest == b.Plan.Artifact.Digest || s.Registry.Fence != nil || s.PreviousRegistry.Fence != nil ||
		s.Registry.Repository != "minka-test-service" || s.PreviousRegistry.Repository != s.Registry.Repository || s.Registry.Operation == s.PreviousRegistry.Operation ||
		domain.Key(s.Registry.Expected) != domain.Key(b.Plan.Artifact) || domain.Key(s.PreviousRegistry.Expected) != domain.Key(old.Plan.Artifact) ||
		!s.KnownGood.Valid(old.Plan) || s.KnownGood.Receipt.ID != old.Key() || s.KnownGood.Receipt.Revision != old.Revision {
		return domain.ErrDenied
	}
	h := pub.Readback
	pub.Readback = ""
	if !domain.Digest(pub.Subject) || pub.Operation != s.Registry.Operation || pub.Registry != p.Registry || pub.Manifest != b.Plan.Artifact.Digest ||
		pub.Source != b.Plan.Artifact.Source || !domain.Digest(pub.Archive) || pub.Archive == LabArchive || pub.Manifest == LabManifest ||
		h != domain.Key("minka.ecr.readback.v1", pub, b.Plan.Artifact) {
		return domain.ErrStale
	}
	return s.Custodian.recorded(ctx, pub.Operation, pub.Subject, "registry-verified", h)
}

// Plan refreshes the prior version through ECS + ECR and independent
// monitoring before creating the exact, separately reviewable write intent.
func (s StagingUpdate) Plan(ctx context.Context, key string) (WriteIntent, string, error) {
	var empty WriteIntent
	if err := s.ready(ctx); err != nil {
		return empty, "", err
	}
	now := time.Now().Unix()
	if key == s.PreviousRegistry.Operation || s.KnownGood.Observed > now || now-s.KnownGood.Observed > s.Previous.Plan.Profile.EvidenceAgeSeconds {
		return empty, "", domain.ErrStale
	}
	next := s.driver(false)
	i, err := next.PlanService(ctx, s.Service, key, false)
	if err != nil {
		return empty, "", err
	}
	if i == nil || i.PreviousRevision != s.Previous.Revision || i.PreviousDigest != s.Previous.Plan.Artifact.Digest {
		return empty, "", domain.ErrStale
	}
	for _, b := range []release.Binding{s.Previous, s.Service} {
		t, e := next.definition(ctx, b)
		if e != nil {
			return empty, "", e
		}
		if aws.ToString(t.ExecutionRoleArn) != "arn:aws:iam::"+b.Destination.Account+":role/minka-test-execution" {
			return empty, "", domain.ErrDenied
		}
	}
	prior, err := s.observer(true).Verify(ctx, s.KnownGood.Receipt)
	if err != nil {
		return empty, "", err
	}
	if !prior.Valid(s.Previous.Plan) {
		return empty, "", domain.ErrDenied
	}
	if _, e := s.independent(ctx, s.Previous, s.PreviousSmoke, prior.Receipt.At); e != nil {
		return empty, "", e
	}
	return *i, s.binding(), nil
}

func (s StagingUpdate) approval(g DeliveryConsent) gate {
	return gate{s.Custodian, g, rollForward, g.Review.Intent, &s.Service.Plan.Profile, s.binding()}
}

// Begin submits once and returns no success receipt. Even a 200 from
// UpdateService is only acceptance. A lost reply moves to Observe, never to
// a retry. No rollback permission is derived from the forward decision.
func (s StagingUpdate) Begin(ctx context.Context, g DeliveryConsent) error {
	q := s.approval(g)
	if s.Published.Scope != g.releaseScope() || s.Service.Plan.Artifact.SBOM != g.Identity.SBOM ||
		g.Review.Expires-g.Review.ApprovedAt <= s.Service.Plan.Profile.ObservationSeconds {
		return domain.ErrDenied
	}
	if e := q.current(ctx); e != nil {
		return e
	}
	ctx, cancel := q.deadline(ctx)
	defer cancel()
	if err := s.ready(ctx); err != nil {
		return err
	}
	if s.ECS == nil {
		return domain.ErrDenied
	}
	opt := s.ECS.Options()
	if opt.BaseEndpoint != nil || opt.EndpointResolver != nil {
		return domain.ErrDenied
	}
	if e := q.confirmPrincipal(ctx, opt.Region, opt.Credentials, opt.HTTPClient); e != nil {
		return e
	}
	intent, _, err := s.Plan(ctx, q.intent.Operation)
	if err != nil {
		return err
	}
	if intent != q.intent {
		return domain.ErrStale
	}
	d := s.driver(false)
	task, err := d.definition(ctx, s.Service)
	if err != nil {
		return err
	}
	if task.ContainerDefinitions[0].LogConfiguration.Options["awslogs-stream-prefix"] != g.Review.Ticket {
		return domain.ErrStale
	}
	if err = q.step(ctx, "reserve", q.service); err != nil {
		return err
	}
	d.Fence = q.fence()
	if err = d.Apply(ctx, s.Service, intent.Operation, false); err != nil {
		return err
	}
	// A concurrent no-op on the target does not prove we submitted the call.
	return s.submitted(ctx, g)
}

func (s StagingUpdate) submitted(ctx context.Context, g DeliveryConsent) error {
	q := s.approval(g)
	if err := s.Custodian.recorded(ctx, q.intent.Operation, g.subject(rollForward), "reserve", q.service); err != nil {
		return err
	}
	return s.Custodian.recorded(ctx, q.intent.Operation, g.subject(rollForward), q.intent.Action, domain.Key(q.intent.Subject(), g.Review.Decision))
}

type RolloutObservation struct {
	State  string
	Proof  string
	Digest string
	At     int64
}

// Read-only with respect to AWS. The first stable observation starts the
// monitoring window. Polling cannot keep extending that window on restart.
func (s StagingUpdate) firstSeen(ctx context.Context, g DeliveryConsent, b release.Binding) (int64, error) {
	op, subject := g.Review.Intent.Operation, g.subject(rollForward)
	if e := s.Custodian.finish(ctx, op, subject, "stable-"+b.Key(), b.Plan.Artifact.Digest); e != nil {
		return 0, e
	}
	var seen int64
	e := s.Custodian.DB.QueryRowContext(ctx, `SELECT recorded_at FROM minka_delivery_v1 WHERE operation=$1 AND step=$2 AND subject=$3`, op, "stable-"+b.Key(), subject).Scan(&seen)
	if e != nil || seen < g.Review.ApprovedAt || seen > time.Now().Unix() {
		return 0, domain.ErrUnknown
	}
	return seen, nil
}

// Observe is one bounded probe, without sleeps, automatic mutation or implicit
// retries. The watchdog is independent of this process and its database.
func (s StagingUpdate) Observe(ctx context.Context, g DeliveryConsent) (RolloutObservation, error) {
	wait := RolloutObservation{State: "reconcile"}
	if e := s.ready(ctx); e != nil {
		return wait, e
	}
	if e := s.submitted(ctx, g); e != nil {
		return wait, e
	}
	if time.Now().Unix() >= g.Review.StopBy {
		return RolloutObservation{State: "stop_and_verify_cleanup"}, domain.ErrStale
	}
	ctx, cancel := context.WithDeadline(ctx, time.Unix(g.Review.StopBy, 0))
	defer cancel()
	op, subject := g.Review.Intent.Operation, g.subject(rollForward)
	rev, e := s.driver(false).Current(ctx, s.Service)
	if errors.Is(e, ErrNoPredecessor) {
		return RolloutObservation{State: "stop_and_verify_cleanup"}, e
	}
	if e != nil {
		return wait, e
	}
	var failureProof string
	e = s.Custodian.DB.QueryRowContext(ctx, `SELECT proof FROM minka_delivery_v1 WHERE operation=$1 AND step='failure-proof' AND subject=$2`, op, subject).Scan(&failureProof)
	failed := e == nil && domain.Digest(failureProof)
	if !failed && !errors.Is(e, sql.ErrNoRows) {
		return wait, domain.ErrUnknown
	}
	prior := rev == s.Previous.Revision
	b := s.Service
	if prior {
		// An unchanged predecessor after a lost acknowledgement is NOT rollback.
		// Require proof that this exact candidate ran and then failed independently.
		if !failed {
			return wait, domain.ErrWait
		}
		b = s.Previous
	} else if rev != b.Revision {
		return wait, domain.ErrStale
	}
	observer := s.observer(prior)
	r, e := observer.Inspect(ctx, b.Key())
	if e != nil {
		return wait, e
	}
	r.At, e = s.firstSeen(ctx, g, b)
	if e != nil {
		return wait, e
	}
	evidence, e := observer.Verify(ctx, r)
	if e != nil {
		return wait, e
	}
	if !evidence.Valid(b.Plan) {
		if prior {
			return RolloutObservation{State: "cleanup_required"}, release.ErrIncident
		}
		if !failed {
			if e = s.Custodian.mark(ctx, op, subject, "failure-proof", domain.Key(b.Key(), evidence)); e != nil {
				return wait, e
			}
		}
		return RolloutObservation{State: "await_native_recovery"}, domain.ErrWait
	}
	if !prior && failed {
		return RolloutObservation{State: "intervention_required"}, release.ErrIncident
	}
	if time.Now().Unix() >= g.Review.StopBy || ctx.Err() != nil {
		return RolloutObservation{State: "stop_and_verify_cleanup"}, domain.ErrStale
	}
	smoke := s.Published.Smoke
	if prior {
		smoke = s.PreviousSmoke
	}
	observation, e := s.independent(ctx, b, smoke, r.At)
	if e != nil {
		return wait, e
	}
	// Recheck the active task and ECR again after the out-of-process probe.
	if _, e = observer.Inspect(ctx, b.Key()); e != nil {
		return wait, e
	}
	if ctx.Err() != nil || time.Now().Unix() >= g.Review.StopBy {
		return RolloutObservation{State: "stop_and_verify_cleanup"}, domain.ErrStale
	}
	state := "staging_verified"
	if prior {
		state = "previous_service_restored"
	}
	result := RolloutObservation{state, domain.Key("minka.observed.v1", subject, b.Key(), evidence, observation), r.Digest, evidence.Observed}
	// Keep a single outcome per state. A repeat still verifies fresh health,
	// but returns the original event instead of creating a second release.
	if e := s.Custodian.mark(ctx, op, subject, state, result.Proof); e != nil && !errors.Is(e, domain.ErrConflict) {
		return wait, e
	}
	e = s.Custodian.DB.QueryRowContext(ctx, `SELECT proof,recorded_at FROM minka_delivery_v1 WHERE operation=$1 AND step=$2 AND subject=$3`, op, state, subject).Scan(&result.Proof, &result.At)
	if e != nil || !domain.Digest(result.Proof) {
		return wait, domain.ErrUnknown
	}
	return result, nil
}
