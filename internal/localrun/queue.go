package localrun

import (
	"context"
	"errors"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
)

// Only the local template can wait. The latest immutable event is the
// queue entry, so removing or superseding it needs no second write model.
const (
	queued     = "queued"
	queueLimit = 4
)

// heads is ordered newest first by committed journal sequence. Never order
// by a wall clock, ticket ID or an untrusted position supplied by the client.
func waitingIDs(heads []Ticket) []string {
	ids := make([]string, 0, queueLimit)
	for i := len(heads) - 1; i >= 0; i-- {
		if heads[i].Stage == queued {
			ids = append(ids, heads[i].ID)
		}
	}
	return ids
}

func (c *change) enqueue(t Ticket, d *Decision) error {
	if t.Stage != awaiting || t.Attempt != 0 || t.Approval != nil || t.Candidate != nil || t.Release != nil || t.Profile.Contract != Profile {
		return domain.ErrConflict
	}
	heads, err := c.j.heads(c.tx)
	if err != nil {
		return err
	}
	if len(waitingIDs(heads)) >= queueLimit {
		return domain.ErrBudget
	}
	t.Approval = d
	t.Problem = ""
	// The same decision is later checked against this adjacent pair. No
	// attempt is allocated until the controller commits queue_started.
	return c.record(&t, reviewer, "spec_approved", queued)
}

// Check both the approved snapshot and, for a later receipt, its one
// permitted successor. No canceled, revised or rejected entry can supply it.
func (j *journal) queueProof(q query, before, admitted, current Ticket, ev Event, d *Decision) error {
	expect := before
	expect.Stage, expect.Problem, expect.Approval = queued, "", d
	expect.Version++
	expect.Updated = d.At
	if before.Approval != nil || before.Attempt != 0 || before.Candidate != nil || before.Release != nil ||
		admitted.subject() != expect.subject() {
		return domain.ErrCorrupt
	}
	if current.Version == admitted.Version {
		if current.subject() != admitted.subject() {
			return domain.ErrStale
		}
		return nil
	}
	if current.Stage == queued {
		return domain.ErrStale
	}
	started, next, err := readRow(q.QueryRow("SELECT "+fields+" FROM events WHERE ticket=? AND version=?", before.ID, admitted.Version+1), j.profile.Workspace)
	if err != nil || next.Previous != ev.Hash || next.Actor != controller || next.Action != "queue_started" || next.At < d.At || next.At >= d.Expires {
		return domain.ErrCorrupt
	}
	expect.Stage, expect.Attempt, expect.Updated = developing, 1, next.At
	expect.Version++
	if started.subject() != expect.subject() {
		return domain.ErrCorrupt
	}
	return nil
}

func (c *change) returnToReview(t Ticket, actor, why string) error {
	// Keep the original expiry. An elapsed window needs a new revision.
	t.Approval = nil
	t.Problem = why
	return c.record(&t, actor, why, awaiting)
}

// Re-read the head, decision, source, and immutable bundle in the same
// transaction as dispatch. A rejected head is fenced before the next one.
// A storage error halts automatic dispatch rather than skipping evidence.
func (j *journal) nextQueued(ctx context.Context, now func() int64) (Ticket, error) {
	c, err := j.begin(ctx, "", now())
	if err != nil {
		return Ticket{}, err
	}
	defer c.tx.Rollback()
	heads, err := j.heads(c.tx)
	if err != nil {
		return Ticket{}, err
	}
	ids := waitingIDs(heads)
	if len(ids) > queueLimit {
		return Ticket{}, domain.ErrCorrupt
	}
	if len(ids) != 0 {
		for _, head := range heads {
			if active(head.Stage) {
				return Ticket{}, domain.ErrBusy
			}
		}
	}
	for _, id := range ids {
		t, ev, err := j.head(c.tx, id)
		if err != nil {
			return Ticket{}, err
		}
		c.current, c.last = t, ev
		if t.Stage != queued || t.Attempt != 0 || c.now < t.Updated || ev.Action != "spec_approved" || ev.Actor != reviewer ||
			t.Approval == nil || t.Version != t.Approval.Version+1 || t.Expires != t.Approval.Expires {
			return Ticket{}, domain.ErrCorrupt
		}
		if err = j.decision(c.tx, t, t.Approval, awaiting); err != nil {
			return Ticket{}, err
		}
		if err = c.validArchive(t); err != nil {
			return Ticket{}, err
		}
		c.now = now()
		if c.now < t.Updated {
			return Ticket{}, domain.ErrStale
		}
		sourceErr := j.checkSource(c.tx, t.Doc.Origin, t.Doc.Draft, t.ID, c.now)
		why := ""
		switch {
		case t.Profile != j.profile:
			why = "queue_changed"
		case c.now >= t.Approval.Expires:
			why = "queue_expired"
		case errors.Is(sourceErr, domain.ErrStale), errors.Is(sourceErr, domain.ErrDenied), errors.Is(sourceErr, domain.ErrConflict), errors.Is(sourceErr, domain.ErrWait):
			why = "queue_source"
		case sourceErr != nil:
			return Ticket{}, sourceErr
		}
		if why != "" {
			if err = c.returnToReview(t, controller, why); err != nil {
				return Ticket{}, err
			}
			continue
		}
		t.Attempt = 1
		if err = c.record(&t, controller, "queue_started", developing); err != nil {
			return Ticket{}, err
		}
		if err = c.tx.Commit(); err != nil {
			return Ticket{}, domain.ErrUnknown
		}
		return t, nil
	}
	return Ticket{}, c.tx.Commit()
}

func (e *engine) controlContext() context.Context {
	if e.lifetime != nil {
		return e.lifetime
	}
	return context.Background()
}

func (e *engine) dispatchLocked() {
	if e.closing || e.busy != "" || e.queueBlocked || e.controlContext().Err() != nil {
		return
	}
	t, err := e.j.nextQueued(e.controlContext(), func() int64 { return time.Now().UnixMilli() })
	if err != nil {
		e.queueBlocked = true
	} else if t.ID != "" {
		e.startLocked(t)
	}
	e.signal()
}

// The local installation has one reviewer principal. Explicit sign-out
// revokes its pending starts in one transaction. An already running job is
// governed by its original cancellation and retry policy.
func (e *engine) withdrawWaiting() (err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	defer func() {
		if err != nil {
			e.queueBlocked = true
		}
		e.signal()
	}()
	c, err := e.j.begin(context.Background(), "", time.Now().UnixMilli())
	if err != nil {
		return err
	}
	defer c.tx.Rollback()
	heads, err := e.j.heads(c.tx)
	if err != nil {
		return err
	}
	for _, id := range waitingIDs(heads) {
		if c.current, c.last, err = e.j.head(c.tx, id); err != nil {
			return err
		}
		if err = c.returnToReview(c.current, reviewer, "queue_withdrawn"); err != nil {
			return err
		}
	}
	if err = c.tx.Commit(); err != nil {
		return domain.ErrUnknown
	}
	return nil
}
