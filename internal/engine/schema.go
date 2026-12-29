package engine

import (
	"context"
	"strings"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/phase"
	"github.com/obahamondev/Minka/internal/store"
)

// SchemaIntent binds a compatibility review to the exact approved migration,
// environment and application switch. It contains no SQL or connection data.
type SchemaIntent struct {
	Operation, Policy, Spec, Approval, Migration, Files, Verification, ForwardFix string
	Action, Environment, Destination, Release, Source, TargetDigest, FailedDigest string
}

func (i SchemaIntent) Subject() string { return domain.Key("schema-readiness.v1", i) }

// SchemaEvidence is read from a trusted, independently authenticated data
// owner. The controller neither executes SQL from tickets nor reverts a DB.
type SchemaEvidence struct {
	Subject, Decision, Schema, PriorDigest, Results string
	Checked, Expires                                int64
	CurrentReader, TargetReader, ApplicationOnly    bool
}

type SchemaVerifier func(context.Context, store.Lease, SchemaIntent) (SchemaEvidence, error)

func (i SchemaIntent) validate(v SchemaEvidence, now, age int64) error {
	if v.Subject != i.Subject() || !domain.Digest(v.Decision) || !domain.Digest(v.Schema) || !domain.Digest(v.Results) || !domain.Digest(v.PriorDigest) || v.PriorDigest == i.TargetDigest || !v.CurrentReader || !v.TargetReader || !v.ApplicationOnly {
		return domain.ErrDenied
	}
	if i.Action == "rollback" && v.PriorDigest != i.FailedDigest {
		return domain.ErrDenied
	}
	if age <= 0 || v.Checked <= 0 || v.Checked > now || now-v.Checked > age || v.Expires <= now || v.Expires-v.Checked > 900 {
		return domain.ErrStale
	}
	return nil
}

func (s *Step) schemaIntent(p deliveryPlans) (*SchemaIntent, error) {
	var d phase.Design
	var c CandidateEvidence
	if s.Inputs["spec"].Decode("architecture.json", &d) != nil || s.Inputs["implement"].Decode("candidate.json", &c) != nil || d.Project != s.Run.Item.Project || d.Revision != s.Run.Item.Revision || d.Base != s.Run.Profile.Base || d.Target != s.Run.Profile.Target || c.Base != d.Base || !domain.SHA(c.Head) || len(c.Files) == 0 || d.Data == "" {
		return nil, domain.ErrCorrupt
	}
	migrationFiles := map[string]string{}
	for path, digest := range c.Files {
		if !phase.SafePath(path) || !domain.Digest(digest) {
			return nil, domain.ErrCorrupt
		}
		normalized := "/" + strings.ToLower(path)
		if strings.Contains(normalized, "/migrations/") || strings.Contains(normalized, "/migration/") {
			migrationFiles[path] = digest
		}
	}
	if d.Migration == "none" {
		if len(migrationFiles) > 0 || d.Destructive || d.ForwardFix != "" || d.MigrationCheck != "" {
			return nil, domain.ErrDenied
		}
		return nil, nil
	}
	if d.Data == "none" || d.Migration != "expand-contract" && d.Migration != "manual" || strings.TrimSpace(d.MigrationCheck) == "" || strings.TrimSpace(d.ForwardFix) == "" || d.Destructive {
		return nil, domain.ErrDenied
	}
	spec, gate := s.Run.Records["spec"].Output, s.Run.Records["spec_gate"].Output
	if !domain.Digest(spec) || !domain.Digest(gate) || !domain.Digest(p.target.Artifact.Digest) || !domain.Digest(p.target.Profile.DestinationHash) || !domain.Digest(p.target.Release) || !domain.SHA(p.target.Artifact.Source) {
		return nil, domain.ErrDenied
	}
	intent := &SchemaIntent{Operation: s.Key(), Policy: s.Run.Profile.Policy, Spec: spec, Approval: gate, Migration: d.Migration, Files: domain.Key(c.Head, c.Files), Verification: domain.Key(d.Data, d.MigrationCheck), ForwardFix: domain.Key(d.ForwardFix), Action: s.Node.ID, Environment: p.target.Profile.Environment, Destination: p.target.Profile.DestinationHash, Release: p.target.Release, Source: p.target.Artifact.Source, TargetDigest: p.target.Artifact.Digest}
	switch intent.Action {
	case "staging":
		if intent.Environment != "staging" {
			return nil, domain.ErrDenied
		}
	case "production":
		if intent.Environment != "production" {
			return nil, domain.ErrDenied
		}
	case "rollback":
		intent.FailedDigest = p.current.Artifact.Digest
		if intent.Environment != "production" || !domain.Digest(intent.FailedDigest) || !p.target.Profile.SchemaCompatible {
			return nil, domain.ErrDenied
		}
	default:
		return nil, domain.ErrDenied
	}
	return intent, nil
}

func (d Delivery) reviewSchema(ctx context.Context, s *Step, p deliveryPlans) (*SchemaEvidence, error) {
	intent, e := s.schemaIntent(p)
	if e != nil || intent == nil {
		return nil, e
	}
	if d.VerifySchema == nil {
		return nil, domain.ErrDenied
	}
	v, e := d.VerifySchema(ctx, s.Lease, *intent)
	if e != nil {
		return nil, e
	}
	if e = intent.validate(v, time.Now().Unix(), p.target.Profile.EvidenceAgeSeconds); e != nil {
		return nil, e
	}
	return &v, nil
}
