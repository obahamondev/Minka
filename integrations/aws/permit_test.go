package awstarget

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/release"
)

// This in-memory authority exists only in tests. Real approval verification,
// revocation and a persistent fenced journal belong to the installation.
func testFence(i WriteIntent) *WriteReview {
	now := time.Now().Unix()
	r := &WriteReview{Intent: i, PeakTasks: 2, StopBy: now + 110, Watchdog: domain.Key("watchdog"), Ticket: "LAB-1", Design: domain.Key("design"), CheckDigest: domain.Key("check"),
		Template: domain.Key("service"), AccountDiff: domain.Key("changes"), IAMEvidence: domain.Key("iam"),
		NetworkEvidence: domain.Key("network"), Quote: domain.Key("quote"), Scan: domain.Key("scan"), Cleanup: domain.Key("cleanup"),
		RequestedBy: "owner", ApprovedBy: "reviewer", CostMicros: new(int64), LimitMicros: new(int64), ApprovedAt: now - 1,
		Expires: now + 100, ScanExpires: now + 120, QuoteExpires: now + 130}
	r.Decision = r.Subject()
	decision := r.Decision
	var used atomic.Bool
	r.Consume = func(ctx context.Context, request, subject string) error {
		if i.Subject() != request || decision != subject || !used.CompareAndSwap(false, true) {
			return domain.ErrDenied
		}
		return nil
	}
	return r
}

func TestWriteReviewScope(t *testing.T) {
	op := WriteIntent{Action: "ecr:PutImage", Operation: domain.Key("op"), Account: "000000000000", Region: "us-east-1",
		Resource: "test", Candidate: "431dff1773ff8d991c3494966511c099733a6c0e", Digest: domain.Key("service"),
		Artifact: domain.Key("artifact"), Destination: domain.Key("inputs")}
	for name, tamper := range map[string]func(r *WriteReview){
		"only budget alert":    func(r *WriteReview) { r.Watchdog = "" },
		"unbounded overlap":    func(r *WriteReview) { r.PeakTasks = 3 },
		"unbounded duration":   func(r *WriteReview) { r.StopBy = r.ApprovedAt + 901 },
		"quote before cleanup": func(r *WriteReview) { r.QuoteExpires = r.StopBy - 1 },
		"no verifier":          func(r *WriteReview) { r.Consume = nil },
		"wrong ticket":         func(r *WriteReview) { r.Ticket = "LAB-2" },
		"self approval":        func(r *WriteReview) { r.ApprovedBy = r.RequestedBy },
		"expired":              func(r *WriteReview) { r.Expires = time.Now().Unix() },
		"not active":           func(r *WriteReview) { r.ApprovedAt = r.Expires - 5 },
		"stale quote":          func(r *WriteReview) { r.QuoteExpires = r.Expires - 1 },
		"stale scan":           func(r *WriteReview) { r.ScanExpires = r.Expires - 1 },
		"interval":             func(r *WriteReview) { r.ApprovedAt -= 901 },
		"missing cap":          func(r *WriteReview) { r.LimitMicros = nil },
		"overspend":            func(r *WriteReview) { *r.CostMicros = 1 },
		"missing diff":         func(r *WriteReview) { r.AccountDiff = "" },
		"swapped digest":       func(r *WriteReview) { r.CheckDigest = op.Digest },
		"missing cleanup":      func(r *WriteReview) { r.Cleanup = "" },
		"revoked": func(r *WriteReview) {
			r.Consume = func(context.Context, string, string) error { return domain.ErrDenied }
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := testFence(op)
			tamper(r)
			r.Decision = r.Subject()
			if err := r.consume(t.Context(), op, nil); err == nil {
				t.Fatal("write admitted")
			}
		})
	}
	r := testFence(op)
	for _, field := range []string{"Account", "Operation", "Artifact", "Destination", "Action", "Region"} {
		other := op
		switch field {
		case "Account":
			other.Account = "111111111111"
		case "Operation":
			other.Operation = domain.Key("retry")
		case "Artifact":
			other.Artifact = domain.Key("replacement")
		case "Destination":
			other.Destination = domain.Key("elsewhere")
		case "Action":
			other.Action = "ecs:UpdateService"
		case "Region":
			other.Region = "us-west-1"
		}
		if r.consume(t.Context(), other, nil) == nil {
			t.Fatal("reused for", field)
		}
	}
	cancelled, stop := context.WithCancel(t.Context())
	stop()
	if !errors.Is(r.consume(cancelled, op, nil), context.Canceled) {
		t.Fatal("cancelled claim")
	}
	attempts := make(chan error, 2)
	for range 2 {
		go func() { attempts <- r.consume(t.Context(), op, nil) }()
	}
	if a, b := <-attempts, <-attempts; (a == nil) == (b == nil) {
		t.Fatal("two writers", a, b)
	}
	rollback := op
	rollback.Action = "ecs:Rollback"
	rollback.PreviousRevision = "test:1"
	rollback.PreviousDigest = domain.Key("broken")
	p := &release.Profile{Target: "ecs-fargate", CostMicros: new(int64), CapMicros: new(int64)}
	grant := testFence(rollback)
	if grant.consume(t.Context(), rollback, p) == nil {
		t.Fatal("schema gate")
	}
	p.SchemaCompatible, p.PermitRollback = true, true
	if grant.consume(t.Context(), rollback, p) != nil || grant.consume(t.Context(), rollback, p) == nil {
		t.Fatal("rollback authority is single use")
	}
}
