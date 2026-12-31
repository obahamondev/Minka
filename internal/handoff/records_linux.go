//go:build linux

package handoff

import (
	"context"
	"time"

	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/domain"
)

// Records names observations that a future independent operator would have
// to corroborate. These are references, not supervisor grants. There is no
// reader of these records from HTTP, CLI options, project files or the UI.
type Records struct {
	Review, Run, Delivery, Acknowledgement                      string
	Operator, Site, Cgroup, Launcher, Isolation, Agent, Checker string
	Budget, Checkout                                            string
	Observed, Expires                                           int64
	// Fence is the current authoritative epoch, distinct from the lease copy.
	Fence int64
	Lease struct {
		Run, Revision, Role, Worker, Input string
		Epoch, Issued, Until               int64
	}
	Decision struct {
		ID, Reviewer, Disposition, Review, Manifest, Subject string
		Revision, Issued, Until                              int64
	}
}

// Compare checks consistency only. Even an exact match yields the original
// disabled receipt. A production authority would have to independently
// authenticate the records and enforce revocation at every effect boundary.
// This contract neither implements that trust service nor issues permits.
func Compare(ctx context.Context, q Inquiry, records Records, recordDigest string, views artifacts.Bundle) (Receipt, error) {
	if !domain.Digest(q.Expect) {
		return Receipt{}, domain.ErrInvalid
	}
	r, err := inspect(ctx, q)
	if err != nil {
		return Receipt{}, err
	}
	return r.compare(records, recordDigest, views, time.Now().Unix())
}

func (r review) compare(a Records, pin string, views artifacts.Bundle, now int64) (Receipt, error) {
	var none Receipt
	v := r.receipt
	if v.Status != "disabled" || v.ExecutionAuthorized || v.LiveVerified || v.Digest != v.digest() || v.ValidUntil <= now ||
		a.Review != v.Digest || a.Run != v.Run || a.Delivery != v.Delivery || a.Operator != v.Operator ||
		a.Agent != r.workerImage || a.Checker != r.checkerImage || a.Agent == a.Checker || a.Budget != v.Budget || a.Checkout != v.Checkout ||
		pin != domain.Key("minka.handoff.records.v1", a) {
		return none, domain.ErrStale
	}
	if a.Acknowledgement != "observed" {
		return none, domain.ErrUnknown
	}
	if !domain.Digest(a.Site) || !domain.Digest(a.Cgroup) || !domain.Digest(a.Launcher) || !domain.Digest(a.Isolation) ||
		a.Observed < r.created || a.Observed > now || a.Expires <= now || a.Expires > min(v.ValidUntil, a.Observed+180) {
		return none, domain.ErrDenied
	}
	d, l := a.Decision, a.Lease
	if !domain.Digest(d.ID) || d.Reviewer != r.reviewer || d.Reviewer == r.creator || d.Disposition != "approved" ||
		d.Review != v.Digest || d.Revision != v.Revision || d.Issued < r.created || d.Issued > now ||
		d.Until <= now || d.Until > min(v.ValidUntil, d.Issued+900) {
		return none, domain.ErrDenied
	}
	m, err := r.contract.CheckPackage(views, r.scope, d.Manifest)
	if err != nil || d.Subject != m.Subject() {
		return none, domain.ErrCorrupt
	}
	if l.Role != "implement" || l.Worker != a.Agent || l.Run != v.Run || l.Revision != v.RevisionDigest || l.Input != d.Subject ||
		a.Fence <= 0 || l.Epoch != a.Fence || l.Issued < max(d.Issued, a.Observed) || l.Issued > now ||
		l.Until <= now || l.Until > min(a.Expires, d.Until, l.Issued+180) {
		return none, domain.ErrStale
	}
	return v, nil
}
