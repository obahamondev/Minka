package awstarget

import (
	"context"
	"database/sql"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	"github.com/obahamondev/Minka/internal/domain"
)

const (
	registryExpiryRole     = "arn:aws:iam::" + trialAccount + ":role/minka-test-ecr-expiry"
	registryExpiryFunction = "arn:aws:lambda:us-east-1:" + trialAccount + ":function:minka-test-ecr-expiry:1"
)

// The only implementation is a test transport in this package. No provider
// credentials, generic client, deletion executor or deployable timer live here.
type expiryRehearsalTransport interface {
	aws.HTTPClient
	registryRehearsalOnly()
}

type registryExpiryPreview struct {
	Receipt, RepositoryARN, Digest string
	RecheckBy                      int64
}

func (p initialPlan) purgeClaim() string {
	return domain.Key("minka.first.expiry.v1", p.subject(), p.Guard, p.Cleanup, registryExpiryFunction, initialRepoARN, p.Service.Manifest, p.StopBy)
}

// A new inventory cannot expand an old authorization. The observed owner,
// creation instant and complete image set must still match the witnessed
// publication. No action on an unconfirmed upload, not even on expiry.
func (p initialPlan) mayPurge(s initialState, r initialRequest) bool {
	if p.Mode != firstECR || p.Account != trialAccount || p.Region != initialRegion || p.Publication.Registry != initialRegistry ||
		p.Workload != "" || p.Service.Manifest == LabManifest || p.Service.Archive == LabArchive || p.Publication.Manifest != p.Service.Manifest ||
		r.Claim != p.purgeClaim() || r.At < p.Until || r.At < p.From+600 || r.At >= p.From+840 || r.At >= p.StopBy ||
		!s.Registry || !s.Image || !s.Guard || s.Network || s.Service || s.Started || s.Next != "drop-digest" ||
		s.Pending != "" || !domain.Digest(s.PublishReads) || !domain.Digest(s.RegistryID) {
		return false
	}
	return r.Evidence == (firstEvidence{RepositoryID: s.RegistryID, Reads: s.PublishReads, ReadCount: 2, Prior: s.Tip,
		Resource: p.resource("drop-digest"), Observation: "deadline-sole-same-instance", Manifest: p.Service.Manifest})
}

func (p initialPlan) verifyPurge(ctx context.Context, tx *sql.Tx, s initialState, in expiryRehearsalTransport) error {
	if s.Next != "drop-digest" || in == nil {
		return domain.ErrDenied
	}
	var receipts int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM minka_delivery_v1 WHERE operation=? AND subject=? AND proof=? AND step='registry-verified'",
		p.Publication.Operation, p.Publication.Subject, p.Publication.Readback).Scan(&receipts); err != nil || receipts != 1 {
		return domain.ErrUnknown
	}
	c := ecr.NewFromConfig(aws.Config{Region: initialRegion, Credentials: aws.AnonymousCredentials{}, RetryMaxAttempts: 1, HTTPClient: in})
	live, err := p.repoSnapshot(ctx, c, "sole")
	if err != nil {
		return err
	}
	if live.Identity != s.RegistryID || live.Reads != s.PublishReads {
		return domain.ErrStale
	}
	return nil
}

// Reserve exactly one emergency digest removal. A missing response requires
// independent readback, not another request at the second alarm. Repository
// teardown, guard retirement and settlement remain independently gated.
func (j *initialTrial) recordRegistryDeadline(ctx context.Context, expected string, e initialEvent, in expiryRehearsalTransport) (registryExpiryPreview, error) {
	var z registryExpiryPreview
	r := e.Request
	if r.Verb != "deadline-purge" || in == nil {
		return z, domain.ErrDenied
	}
	if err := j.recordSafety(ctx, expected, e, in); err != nil {
		return z, err
	}
	return registryExpiryPreview{e.digest(), initialRepoARN, j.p.Service.Manifest, min(r.At+5, j.p.StopBy, j.p.From+840)}, nil
}
