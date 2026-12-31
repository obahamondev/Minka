package awstarget

import (
	"context"
	"encoding/json"

	"github.com/obahamondev/Minka/internal/domain"
)

const firstTimerRole = "arn:aws:iam::" + trialAccount + ":role/minka-test-stop-execution"

// No GitHub runner or session is needed to record the independent safety
// signal. This offline-only receipt cannot authorize a start, resource
// deletion, another publisher, another account, or even a second stop.
// A lost stop reply leaves exactly one pending readback.
type stopPreview struct {
	Cluster, Service, Plan, Receipt string
	Desired                         int32
}

func (p initialPlan) timerClaim() string {
	return domain.Key("minka.first.stop-only.v1", p.subject(), p.Guard, p.Workload, p.StopBy)
}
func (p initialPlan) mayDrain(s initialState, r initialRequest) bool {
	if p.Mode != firstECS || p.Account != trialAccount || p.Region != initialRegion || !s.Service || !s.Guard || !s.Network ||
		!s.Registry || !s.Image || s.Stopped || !domain.Digest(s.Topology) || !domain.Digest(p.Workload) ||
		r.Claim != p.timerClaim() || r.At < p.Until || r.At < p.From+600 || r.At >= p.From+840 || r.At >= p.StopBy {
		return false
	}
	return (s.Next == "start" && s.Pending != "") || (s.Next == "health" && s.Started) || (s.Next == "stop" && s.Started && s.Pending == "")
}

func (j *initialTrial) recordDeadline(ctx context.Context, expected string, e initialEvent) (stopPreview, error) {
	var z stopPreview
	p, r := j.p, e.Request
	if r.Verb != "deadline-stop" || r.Role != firstTimerRole || r.Plan != p.subject() || r.Previous != expected || j.now() < r.At || j.now()-r.At > 5 {
		return z, domain.ErrDenied
	}
	if err := j.recordSafety(ctx, expected, e, nil); err != nil {
		return z, err
	}
	return stopPreview{"minka-test", "arn:aws:ecs:us-east-1:" + trialAccount + ":service/minka-test/minka-test-service", p.subject(), e.digest(), 0}, nil
}

// Timer actions are limited to compensation. They share the admission lock,
// not the failed controller's OIDC session. No action can clear its own reservation.
func (j *initialTrial) recordSafety(ctx context.Context, expected string, e initialEvent, transport expiryRehearsalTransport) error {
	p, r := j.p, e.Request
	if (r.Verb != "deadline-stop" && r.Verb != "deadline-purge") || (r.Verb == "deadline-purge") != (transport != nil) ||
		r.Plan != p.subject() || r.Previous != expected || j.now() < r.At || j.now()-r.At > 5 {
		return domain.ErrDenied
	}
	tx, err := j.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.ErrUnknown
	}
	defer tx.Rollback()
	// Own the same slot and fence as the original admission. Do not acquire
	// a new slot or recover a lost witness by trusting local state alone.
	var owner string
	if tx.QueryRowContext(ctx, `SELECT owner FROM minka_first_slot_v1 INNER JOIN minka_first_once_v1
 ON owner=plan WHERE slot=1 AND operation=? AND hold=?`, p.Publication.Operation, p.Hold).Scan(&owner) != nil || owner != r.Plan {
		return domain.ErrDenied
	}
	s, err := j.replay(ctx, tx, expected)
	if err != nil {
		return err
	}
	n, err := j.reduce(s, e)
	if err != nil {
		return err
	}
	if n.Pending != e.digest() || !n.Failed || n.Stopped || n.Verified || (r.Verb == "deadline-stop" && n.Next != "stop") {
		return domain.ErrDenied
	}
	if r.Verb == "deadline-purge" {
		if err := p.verifyPurge(ctx, tx, n, transport); err != nil {
			return err
		}
	}
	b, err := json.Marshal(e)
	if err != nil {
		return domain.ErrInvalid
	}
	if j.now() >= p.StopBy || j.now() >= p.From+840 || j.now() < r.At || j.now()-r.At >= 5 {
		return domain.ErrStale
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO minka_first_event_v1(plan,seq,tip,claim,payload) VALUES(?,?,?,?,?)", r.Plan, n.Seq, n.Tip, r.Claim, b); err != nil {
		return domain.ErrConflict
	}
	if tx.Commit() != nil {
		return domain.ErrUnknown
	}
	return nil
}
