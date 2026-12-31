package localrun

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"regexp"
	"slices"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
)

type Command struct {
	Workspace string  `json:"workspace"`
	Key       string  `json:"key"`
	Action    string  `json:"action"`
	Ticket    string  `json:"ticket,omitempty"`
	Version   int     `json:"version,omitempty"`
	Revision  int     `json:"revision,omitempty"`
	Manifest  string  `json:"manifest,omitempty"`
	Subject   string  `json:"subject,omitempty"`
	Draft     *Draft  `json:"draft,omitempty"`
	Origin    *Origin `json:"origin,omitempty"`
	Preview   string  `json:"preview,omitempty"`
	Reason    string  `json:"reason,omitempty"`
	Expires   int64   `json:"expires,omitempty"`
}

type Result struct {
	ID     string `json:"id"`
	Replay bool   `json:"replay"`
}

var keyPattern = regexp.MustCompile("^[a-zA-Z0-9_-]{16,80}$")

const (
	awaiting    = "awaiting_review"
	developing  = "developing"
	building    = "building"
	verifying   = "testing"
	packing     = "packaging"
	staged      = "awaiting_release"
	starting    = "starting"
	probing     = "probing"
	live        = "live"
	stopping    = "stopping"
	stopped     = "rolled_back"
	uncertain   = "closure_unconfirmed"
	interrupted = "interrupted"
	failed      = "failed"
	rejected    = "rejected"
	canceled    = "canceled"
)

func working(stage string) bool {
	return stage == developing || stage == building || stage == verifying || stage == packing
}
func active(stage string) bool {
	return working(stage) || stage == starting || stage == probing || stage == live || stage == stopping || stage == uncertain
}
func (a Command) validFor(t Ticket) bool {
	return a.Workspace == t.Profile.Workspace && a.Ticket == t.ID && a.Version == t.Version && a.Revision == t.Revision && a.Manifest == t.Doc.Manifest && a.Subject == t.subject()
}

func (c *change) submit(a Command, t Ticket) error {
	if a.Draft == nil || !domain.Digest(a.Preview) {
		return domain.ErrInvalid
	}
	if t.ID != "" {
		stored := t.Doc.Origin
		if (stored == nil) != (a.Origin == nil) || stored != nil && (a.Origin.Provider != stored.Provider || a.Origin.Native != stored.Native) {
			return domain.ErrDenied
		}
	}
	if err := c.j.checkSource(c.tx, a.Origin, *a.Draft, t.ID, c.now); err != nil {
		return err
	}
	if t.ID == "" {
		id, err := c.nextID()
		if err != nil {
			return err
		}
		t.ID = id
		if a.Origin != nil {
			if _, err = c.tx.Exec("INSERT INTO source_imports VALUES(?,?,?)", a.Origin.Provider, a.Origin.Native, id); err != nil {
				return err
			}
		}
	} else if active(t.Stage) || t.Revision >= 20 {
		return domain.ErrConflict
	}
	doc, err := reviewFrom(c.j.profile, *a.Draft, t.ID, t.Revision+1, time.UnixMilli(c.now).UTC(), a.Origin)
	if err != nil {
		return err
	}
	if doc.doc.Pin != a.Preview {
		return domain.ErrStale
	}
	if t.Revision != 0 && t.Doc.Pin == a.Preview && t.Stage == awaiting && c.now < t.Expires {
		return domain.ErrConflict
	}
	if err = c.put(doc.zip); err != nil {
		return err
	}
	t = Ticket{ID: t.ID, Version: t.Version, Profile: c.j.profile, Creator: creator, Revision: t.Revision + 1, At: c.now, Doc: doc.doc}
	if err = c.record(&t, creator, a.Action, "intake"); err != nil {
		return err
	}
	if err = c.record(&t, controller, "routed", "triage"); err != nil {
		return err
	}
	t.Expires = c.now + reviewTTL.Milliseconds()
	return c.record(&t, controller, "manifest_sealed", awaiting)
}

func (c *change) validArchive(t Ticket) error {
	r, err := t.verifyReview()
	if err != nil {
		return err
	}
	b, err := object(c.tx, t.Doc.Archive)
	if err != nil || !bytes.Equal(b, r.zip) {
		return domain.ErrCorrupt
	}
	return nil
}

// Validate against the immutable pre-decision row, not just fields copied
// into the latest snapshot. A release is a different authorization purpose.
func (j *journal) decision(q query, t Ticket, d *Decision, stage string) error {
	if d == nil || d.Actor != reviewer || t.Creator == d.Actor || d.At >= d.Expires || d.Version < 1 || d.Version >= t.Version ||
		(stage != awaiting && stage != staged) {
		return domain.ErrDenied
	}
	before, prev, err := readRow(q.QueryRow("SELECT "+fields+" FROM events WHERE ticket=? AND version=?", t.ID, d.Version), j.profile.Workspace)
	if err != nil || before.Stage != stage || before.Version != d.Version || before.subject() != d.Subject ||
		before.Revision != t.Revision || before.Profile != t.Profile || before.Doc.Manifest != t.Doc.Manifest || before.Expires != d.Expires || before.Updated > d.At {
		return domain.ErrStale
	}
	// A matching pre-decision subject alone cannot establish who approved
	// it, whether they approved at all, or the actual time of the decision.
	after, ev, err := readRow(q.QueryRow("SELECT "+fields+" FROM events WHERE ticket=? AND version=?", t.ID, d.Version+1), j.profile.Workspace)
	if err != nil || ev.Previous != prev.Hash || ev.Actor != reviewer || ev.At != d.At ||
		after.Revision != before.Revision || after.Doc.Manifest != before.Doc.Manifest || after.Profile != before.Profile {
		return domain.ErrCorrupt
	}
	saved, action, target := after.Approval, "spec_approved", developing
	if stage == awaiting && after.Stage == queued {
		if err = j.queueProof(q, before, after, t, ev, d); err != nil {
			return err
		}
		target = queued
	}
	if stage == staged {
		saved, action, target = after.Release, "local_release_approved", starting
	}
	if saved == nil || *saved != *d || ev.Action != action || ev.Stage != target {
		return domain.ErrCorrupt
	}
	if stage == staged && (before.Package != t.Package || before.Binary != t.Binary || domain.Key(before.Candidate, before.Build, before.QA, before.Image, before.Service, before.Approval) != domain.Key(t.Candidate, t.Build, t.QA, t.Image, t.Service, t.Approval)) {
		return domain.ErrCorrupt
	}
	return nil
}

func (c *change) apply(actor string, a Command) error {
	t := c.current
	if actor != creator && actor != reviewer || a.Workspace != c.j.profile.Workspace {
		return domain.ErrDenied
	}
	if a.Action != "enqueue" && a.Expires != 0 {
		return domain.ErrInvalid
	}
	if (a.Action == "approve" || a.Action == "enqueue" || a.Action == "withdraw" || a.Action == "reject" || a.Action == "release") && (actor != reviewer || actor == t.Creator) {
		return domain.ErrDenied
	}
	if (a.Action == "create" || a.Action == "revise" || a.Action == "retry" || a.Action == "renew_release") && actor != creator {
		return domain.ErrDenied
	}
	if a.Action == "create" {
		if a.Ticket != "" || a.Manifest != "" || a.Version != 0 || a.Revision != 0 || a.Subject != "" || a.Reason != "" {
			return domain.ErrInvalid
		}
		return c.submit(a, t)
	}
	if !a.validFor(t) || c.now < t.Updated {
		return domain.ErrStale
	}
	if a.Action != "reject" && a.Reason != "" {
		return domain.ErrInvalid
	}
	if a.Action == "revise" {
		return c.submit(a, t)
	}
	if a.Draft != nil || a.Preview != "" || a.Origin != nil {
		return domain.ErrInvalid
	}
	if a.Action == "enqueue" || a.Action == "approve" || a.Action == "release" || a.Action == "renew_release" || a.Action == "retry" {
		if err := c.j.checkSource(c.tx, t.Doc.Origin, t.Doc.Draft, t.ID, c.now); err != nil {
			return err
		}
	}
	if t.Profile != c.j.profile && a.Action != "rollback" && a.Action != "cancel" {
		return domain.ErrStale
	}
	switch a.Action {
	case "withdraw":
		if t.Stage != queued {
			return domain.ErrConflict
		}
		return c.returnToReview(t, actor, "queue_withdrawn")
	case "approve", "enqueue", "reject", "release":
		if c.now >= t.Expires {
			return domain.ErrStale
		}
		if err := c.validArchive(t); err != nil {
			return err
		}
		d := &Decision{Actor: actor, Subject: a.Subject, Version: t.Version, Expires: t.Expires, At: c.now}
		switch a.Action {
		case "reject":
			if t.Stage != queued && t.Stage != awaiting && t.Stage != staged {
				return domain.ErrConflict
			}
			if !slices.Contains([]string{"scope", "tests", "risk"}, a.Reason) {
				return domain.ErrInvalid
			}
			if t.Stage == queued {
				t.Approval = nil
			}
			t.Problem = a.Reason
			return c.record(&t, actor, "changes_requested", rejected)
		case "enqueue":
			if a.Expires != t.Expires {
				return domain.ErrStale
			}
			return c.enqueue(t, d)
		case "approve":
			if t.Stage != awaiting {
				return domain.ErrConflict
			}
			t.Problem = ""
			t.Approval = d
			t.Attempt = 1
			return c.record(&t, actor, "spec_approved", developing)
		case "release":
			if t.Stage != staged {
				return domain.ErrConflict
			}
			if err := c.verifyRelease(t); err != nil {
				return err
			}
			t.Release = d
			return c.record(&t, actor, "local_release_approved", starting)
		}
	case "renew_release":
		if t.Stage != staged || c.now < t.Expires {
			return domain.ErrDenied
		}
		if err := c.verifyRelease(t); err != nil {
			return err
		}
		t.Expires = c.now + reviewTTL.Milliseconds()
		return c.record(&t, actor, "fresh_release_requested", staged)
	case "retry":
		if t.Stage != interrupted || t.Attempt >= 3 || t.Release != nil || t.Approval == nil || c.now >= t.Approval.Expires {
			return domain.ErrDenied
		}
		if err := c.validArchive(t); err != nil {
			return err
		}
		if err := c.j.decision(c.tx, t, t.Approval, awaiting); err != nil {
			return err
		}
		stage := developing
		if t.Candidate != nil {
			stage = building
		}
		if t.Build != nil {
			stage = verifying
		}
		if t.QA != nil {
			stage = packing
		}
		t.Attempt++
		t.Problem = ""
		return c.record(&t, actor, "resume_checkpoint", stage)
	case "cancel":
		if !working(t.Stage) && t.Stage != queued && t.Stage != awaiting && t.Stage != staged {
			return domain.ErrConflict
		}
		if t.Stage == queued {
			t.Approval = nil
		}
		return c.record(&t, actor, "authority_withdrawn", canceled)
	case "rollback":
		if t.Stage != live && t.Stage != probing && t.Stage != starting && t.Stage != uncertain {
			return domain.ErrConflict
		}
		return c.record(&t, actor, "stop_requested", stopping)
	}
	return domain.ErrInvalid
}

func (j *journal) delivery(q query, actor, key string) (id, fp string, err error) {
	if actor != creator && actor != reviewer || !keyPattern.MatchString(key) {
		return "", "", domain.ErrDenied
	}
	err = q.QueryRow("SELECT ticket,fingerprint FROM deliveries WHERE actor=? AND k=?", actor, key).Scan(&id, &fp)
	return
}

// Delivery, snapshot, artifacts and audit events commit together. Replaying
// an accepted key returns the ticket ID only and never schedules more work.
func (j *journal) execute(ctx context.Context, actor string, a Command, at int64, busy bool) (Result, Ticket, error) {
	var none Result
	if !keyPattern.MatchString(a.Key) || a.Workspace != j.profile.Workspace || (a.Action == "enqueue" && actor != reviewer) {
		return none, Ticket{}, domain.ErrDenied
	}
	c, err := j.begin(ctx, a.Ticket, at)
	if err != nil {
		return none, Ticket{}, err
	}
	defer c.tx.Rollback()
	id, fp, err := j.delivery(c.tx, actor, a.Key)
	expected := domain.Key(Profile, actor, a)
	if err == nil {
		if fp != expected {
			return none, Ticket{}, domain.ErrConflict
		}
		return Result{id, true}, Ticket{}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return none, Ticket{}, err
	}
	// Queueing is an explicit reviewer decision. Never transform a 409,
	// retry or release request into a deferred start.
	if !busy && a.Action == "enqueue" {
		return none, Ticket{}, domain.ErrStale
	}
	if busy && (a.Action == "approve" || a.Action == "release" || a.Action == "retry") {
		return none, Ticket{}, domain.ErrBusy
	}
	if err = c.apply(actor, a); err != nil {
		return none, Ticket{}, err
	}
	if _, err = c.tx.Exec("INSERT INTO deliveries VALUES(?,?,?,?)", actor, a.Key, expected, c.current.ID); err != nil {
		return none, Ticket{}, err
	}
	if err = c.tx.Commit(); err != nil {
		return none, Ticket{}, domain.ErrUnknown
	}
	return Result{ID: c.current.ID}, c.current, nil
}
