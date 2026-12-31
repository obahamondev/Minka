package awstarget

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"database/sql"
	"errors"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/release"
)

// The broker pins reviewer keys at installation. No credential, environment
// lookup, signing key, automatic trust enrollment or live runner is provided.
type ReleaseCustodian struct {
	DB                            *sql.DB
	Reviewer, Controller, Account string
	ReviewerKey                   ed25519.PublicKey
	AttestorKey                   ed25519.PublicKey
	// Live must fail unless the running identity, ticket version, grant,
	// exclusive lease, spend hold and independent watchdog all remain valid.
	// It is called again before every provider mutation.
	Live func(context.Context, LeaseCheck) error
}
type LeaseCheck struct {
	Operation, Subject, Decision, Ticket, Design, Actor, Role, Account, Region, Session, Watchdog, SpendHold string
	Revision, Fence, Expires, StopBy, Micros                                                                 int64
}

// The attestor must validate the issuer's live claims and effective policies,
// including branch protection for the GitHub environment. These are signed
// observations, never a bearer token or a caller-provided AWS profile.
type Attestation struct {
	Issuer, Audience, Repository, Ref, Controller, Environment, Role, Session, Principal string
	Ticket, Design, SpendHold, Watchdog, Artifact, Target, Service, Scan, SBOM           string
	Profile                                                                              string
	RepositoryID, RunID, Revision, Fence, TicketExpires, SessionExpires, CheckedAt       int64
}
type DeliveryConsent struct {
	Review                            WriteReview
	Identity                          Attestation
	HumanSignature, AttestorSignature []byte
}

const (
	publishBundle = "service-config-layer-manifest-v1"
	rollForward   = "update-reviewed-service-v1"
)

func (c DeliveryConsent) subject(purpose string) string {
	return domain.Key("minka.delivery.v1", purpose, c.Review.Subject(), c.Identity)
}
func (c DeliveryConsent) attestation(purpose string) string {
	return domain.Key("minka.delivery.witness.v1", c.subject(purpose))
}

// Only an installation-owned durable journal belongs here. Never create it
// inside a checkout or in the submitting workflow's ephemeral filesystem.
func InitializeDeliveryJournal(ctx context.Context, db *sql.DB) error {
	if db == nil {
		return domain.ErrDenied
	}
	_, e := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS minka_delivery_v1(
 operation TEXT NOT NULL, step TEXT NOT NULL, subject TEXT NOT NULL,
 proof TEXT NOT NULL, recorded_at INTEGER NOT NULL,
 PRIMARY KEY (operation,step))`)
	if e != nil {
		return domain.ErrUnknown
	}
	return nil
}

func (c ReleaseCustodian) verify(ctx context.Context, g DeliveryConsent, purpose string, i WriteIntent, p *release.Profile, service string) error {
	r, w := g.Review, g.Identity
	if c.Account != i.Account || w.Controller != c.Controller || !domain.Digest(w.Principal) || c.DB == nil || c.Live == nil || r.Consume != nil || !domain.ID(c.Reviewer) || r.ApprovedBy != c.Reviewer ||
		len(c.ReviewerKey) != ed25519.PublicKeySize || len(c.AttestorKey) != ed25519.PublicKeySize || bytes.Equal(c.ReviewerKey, c.AttestorKey) ||
		!ed25519.Verify(c.ReviewerKey, []byte(g.subject(purpose)), g.HumanSignature) ||
		!ed25519.Verify(c.AttestorKey, []byte(g.attestation(purpose)), g.AttestorSignature) {
		return domain.ErrDenied
	}
	if err := g.checkScope(purpose, i, p, service); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	q := LeaseCheck{Operation: i.Operation, Subject: g.subject(purpose), Decision: r.Decision, Ticket: r.Ticket, Design: r.Design,
		Actor: c.Reviewer, Role: w.Role, Account: i.Account, Region: i.Region, Session: w.Session, Watchdog: r.Watchdog,
		SpendHold: w.SpendHold, Revision: w.Revision, Fence: w.Fence, Expires: r.Expires, StopBy: r.StopBy, Micros: *r.CostMicros}
	if c.Live(ctx, q) != nil {
		return domain.ErrDenied
	}
	if !r.current() || r.Subject() != r.Decision || ctx.Err() != nil {
		return domain.ErrStale
	}
	return ctx.Err()
}

// One operation is an indivisible authorization. The reserve record remains
// after process loss, including a timeout before the first remote response.
// An ambiguous operation must be reconciled by readback. Never resubmit.
func (c ReleaseCustodian) mark(ctx context.Context, op, subject, step, proof string) error {
	if c.DB == nil || !domain.Digest(op) || !domain.Digest(subject) || !domain.ID(step) || !domain.Digest(proof) {
		return domain.ErrDenied
	}
	res, err := c.DB.ExecContext(ctx, `INSERT INTO minka_delivery_v1(operation,step,subject,proof,recorded_at)
 VALUES($1,$2,$3,$4,$5) ON CONFLICT(operation,step) DO NOTHING`, op, step, subject, proof, time.Now().Unix())
	if err != nil {
		return domain.ErrUnknown
	}
	count, err := res.RowsAffected()
	if err != nil {
		return domain.ErrUnknown
	}
	if count != 1 {
		return domain.ErrConflict
	}
	return nil
}

func (c ReleaseCustodian) bound(ctx context.Context, op, subject string) error {
	if c.DB == nil {
		return domain.ErrDenied
	}
	var actual string
	if e := c.DB.QueryRowContext(ctx, `SELECT subject FROM minka_delivery_v1 WHERE operation=$1 AND step='reserve'`, op).Scan(&actual); e != nil || actual != subject {
		return domain.ErrDenied
	}
	return nil
}

type gate struct {
	council ReleaseCustodian
	grant   DeliveryConsent
	purpose string
	intent  WriteIntent
	profile *release.Profile
	service string
}

func (g gate) current(ctx context.Context) error {
	return g.council.verify(ctx, g.grant, g.purpose, g.intent, g.profile, g.service)
}
func (g gate) step(ctx context.Context, name, proof string) error {
	if err := g.current(ctx); err != nil {
		return err
	}
	op, subject := g.intent.Operation, g.grant.subject(g.purpose)
	if name != "reserve" {
		if e := g.council.bound(ctx, op, subject); e != nil {
			return e
		}
	}
	if err := g.council.mark(ctx, op, subject, name, proof); err != nil {
		return err
	}
	return g.current(ctx)
}
func (g gate) fence() *WriteReview {
	r := g.grant.Review
	r.Consume = func(ctx context.Context, intent, decision string) error {
		if decision != g.grant.Review.Decision || intent != g.intent.Subject() {
			return domain.ErrDenied
		}
		return g.step(ctx, g.intent.Action, domain.Key(intent, decision))
	}
	return &r
}
func (g gate) deadline(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithDeadline(ctx, time.Unix(g.grant.Review.Expires, 0))
}

func (c ReleaseCustodian) recorded(ctx context.Context, op, subject, step, proof string) error {
	if c.DB == nil {
		return domain.ErrDenied
	}
	var got string
	err := c.DB.QueryRowContext(ctx, `SELECT proof FROM minka_delivery_v1 WHERE operation=$1 AND step=$2 AND subject=$3`, op, step, subject).Scan(&got)
	if err != nil || got != proof {
		return domain.ErrDenied
	}
	return nil
}
func (c ReleaseCustodian) finish(ctx context.Context, op, subject, step, proof string) error {
	e := c.mark(ctx, op, subject, step, proof)
	if errors.Is(e, domain.ErrConflict) {
		return c.recorded(ctx, op, subject, step, proof)
	}
	return e
}

// checkScope is a local consistency check. It cannot authenticate a signature,
// acquire a lease, reserve budget or authorize a provider call.
func (g DeliveryConsent) checkScope(purpose string, i WriteIntent, p *release.Profile, service string) error {
	r, w := g.Review, g.Identity
	if r.Consume != nil || !domain.Digest(w.Principal) {
		return domain.ErrDenied
	}
	if err := r.validFor(i, p); err != nil {
		return err
	}
	if !r.current() {
		return domain.ErrStale
	}
	if *r.CostMicros <= 0 || *r.LimitMicros <= 0 {
		return domain.ErrBudget
	}
	role, roleName := "", ""
	switch purpose {
	case publishBundle:
		if i.Action != "ecr:PutImage" {
			return domain.ErrDenied
		}
		role = "publish"
		roleName = "ecr-publisher"
	case rollForward:
		if i.Action != "ecs:UpdateService" || p == nil || p.Validate() != nil || p.Project != "minka-test" || p.Environment != "staging" || !p.PermitRollback || !p.SchemaCompatible || time.Now().Unix()+p.ObservationSeconds >= r.Expires {
			return domain.ErrDenied
		}
		role = "deploy"
		roleName = "deploy"
	default:
		return domain.ErrDenied
	}
	// A live issuer must additionally verify protected environment reviewers,
	// the immutable workflow revision and STS identity. A name is not authority.
	if w.Issuer != "https://token.actions.githubusercontent.com" || w.Audience != "sts.amazonaws.com" ||
		w.Profile != "minka.aws.protected-test.v1" || w.RepositoryID != 1515739487 || w.RunID <= 0 || w.Repository != "obahamondev/Minka" || w.Ref != "refs/heads/codex/readiness-review" ||
		w.Environment != "minka-test-"+role || w.Role != "arn:aws:iam::"+i.Account+":role/minka-test-"+roleName ||
		i.Region != "us-east-1" || !domain.SHA(w.Controller) || !domain.Digest(w.Session) || w.Ticket != r.Ticket ||
		w.Design != r.Design || w.Revision < 1 || w.Fence < 1 || !domain.Digest(w.SpendHold) || w.Watchdog != r.Watchdog ||
		w.Target != i.Destination || w.Artifact != i.Artifact || !domain.Digest(service) || w.Service != service || w.Scan != r.Scan ||
		!domain.Digest(w.SBOM) {
		return domain.ErrDenied
	}
	now := time.Now().Unix()
	if w.CheckedAt <= 0 || w.CheckedAt > r.ApprovedAt || r.ApprovedAt-w.CheckedAt > 300 || w.SessionExpires < r.Expires ||
		w.TicketExpires < r.Expires || w.SessionExpires <= now || w.SessionExpires > w.CheckedAt+900 {
		return domain.ErrStale
	}
	return nil
}
