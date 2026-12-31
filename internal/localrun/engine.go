package localrun

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/pilot"
)

// A single bounded lane belongs to this installation. It does not implement
// the provider worker interface and has no access to the handoff outbox.
type engine struct {
	j            *journal
	work         string
	mu           sync.Mutex
	busy         string
	cancel       context.CancelFunc
	wait         sync.WaitGroup
	closing      bool
	lifetime     context.Context
	queueBlocked bool
	notified     chan struct{}
}

func openEngine(ctx context.Context, root, operator string) (*engine, error) {
	tmp, err := os.MkdirTemp("", "minka-compiler-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	probe, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	base, err := pilot.LocalTools(probe, tmp)
	if err != nil {
		return nil, err
	}
	j, err := openJournal(root, operator, base)
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			j.close()
		}
	}()
	work := filepath.Join(root, "work")
	for _, name := range []string{work, filepath.Join(work, "go-cache")} {
		if err = os.Mkdir(name, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		st, e := os.Lstat(name)
		if e != nil || !isPrivate(st, true) {
			return nil, domain.ErrDenied
		}
	}
	e := &engine{j: j, work: work, lifetime: ctx, notified: make(chan struct{})}
	if err = e.recover(); err != nil {
		return nil, err
	}
	ok = true
	return e, nil
}

func (e *engine) close() {
	e.mu.Lock()
	e.closing = true
	if e.cancel != nil {
		e.cancel()
	}
	e.signal()
	e.mu.Unlock()
	e.wait.Wait()
	e.j.close()
}
func (e *engine) signal() {
	close(e.notified)
	e.notified = make(chan struct{})
}
func (e *engine) submit(ctx context.Context, actor string, a Command) (Result, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closing {
		return Result{}, domain.ErrBusy
	}
	if e.queueBlocked && (a.Action == "enqueue" || a.Action == "approve" || a.Action == "retry" || a.Action == "release") {
		return Result{}, domain.ErrCorrupt
	}
	result, t, err := e.j.execute(ctx, actor, a, time.Now().UnixMilli(), e.busy != "")
	if err != nil || result.Replay {
		return result, err
	}
	if e.busy == t.ID && (t.Stage == canceled || t.Stage == stopping) {
		e.cancel()
	}
	if working(t.Stage) || t.Stage == starting {
		e.startLocked(t)
	} else if t.Stage == stopping && e.busy != t.ID {
		if err = e.confirmClosed(t, "closure_rechecked", ""); err != nil {
			return result, domain.ErrUnknown
		}
	}
	e.signal()
	return result, nil
}

// The only entry to the lane. Keep the mutex until the next FIFO
// claim commits, so a newly arrived command cannot jump the queue.
func (e *engine) startLocked(t Ticket) {
	run, cancel := context.WithCancel(e.controlContext())
	e.busy, e.cancel = t.ID, cancel
	e.wait.Go(func() {
		defer cancel()
		e.run(run, t)
		e.mu.Lock()
		defer e.mu.Unlock()
		e.busy, e.cancel = "", nil
		if e.closing || e.queueBlocked {
			e.signal()
		} else {
			e.dispatchLocked()
		}
	})
}

func (j *journal) heads(q query) ([]Ticket, error) {
	rows, err := q.Query("SELECT " + fields + " FROM events WHERE seq IN (SELECT max(seq) FROM events GROUP BY ticket) ORDER BY seq DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	all := []Ticket{}
	for rows.Next() {
		t, _, err := readRow(rows, j.profile.Workspace)
		if err != nil {
			return nil, err
		}
		all = append(all, t)
	}
	return all, rows.Err()
}

// Recovery never resumes a network listener or consumes another approval.
// Only the creator can explicitly retry a verified pre-launch checkpoint.
func (e *engine) recover() error {
	all, err := e.j.heads(e.j.db)
	if err != nil {
		return err
	}
	for _, t := range all {
		if working(t.Stage) {
			t.Problem = "restart"
			if err = e.recordLocked(&t, "checkpoint_recovered", interrupted); err != nil {
				return err
			}
		} else if active(t.Stage) {
			if err = e.confirmClosed(t, "restart_reconciled", "restart"); err != nil {
				return err
			}
		}
	}
	return nil
}

// Compare-and-append fences a canceled or superseded attempt, even if the
// compiler had already produced bytes when the command arrived.
func (e *engine) recordLocked(t *Ticket, action, stage string, objects ...[]byte) error {
	c, err := e.j.begin(context.Background(), t.ID, time.Now().UnixMilli())
	if err != nil {
		return err
	}
	defer c.tx.Rollback()
	if c.current.Version != t.Version || c.current.Revision != t.Revision || c.current.Attempt != t.Attempt || c.current.Stage != t.Stage ||
		c.current.Profile != t.Profile || c.current.Doc.Manifest != t.Doc.Manifest {
		return domain.ErrStale
	}
	for _, v := range objects {
		if err = c.put(v); err != nil {
			return err
		}
	}
	next := *t
	if err = c.record(&next, controller, action, stage); err != nil {
		return err
	}
	if err = c.tx.Commit(); err != nil {
		return domain.ErrUnknown
	}
	*t = next
	e.signal()
	return nil
}
func (e *engine) step(ctx context.Context, t *Ticket, action, stage string, objects ...[]byte) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	return e.recordLocked(t, action, stage, objects...)
}

func (e *engine) run(ctx context.Context, t Ticket) {
	if t.Stage == starting {
		e.launch(ctx, t)
		return
	}
	work, cancel := context.WithTimeout(ctx, workTTL)
	defer cancel()
	if err := e.develop(work, &t); err != nil {
		e.stopWork(t, err, work.Err() != nil)
	}
}

// The worker prepares the next snapshot before SQLite commits its objects.
// A timeout can land between those two steps. Resume only from the journal,
// including a commit whose acknowledgement was lost. Never advance a later
// attempt or bring back work canceled by the operator.
func (e *engine) stopWork(pending Ticket, cause error, timedOut bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	t, _, err := e.j.head(e.j.db, pending.ID)
	unknown := errors.Is(cause, domain.ErrUnknown)
	if err != nil || !working(t.Stage) || t.Profile != pending.Profile ||
		t.Revision != pending.Revision || t.Attempt != pending.Attempt || t.Doc.Manifest != pending.Doc.Manifest ||
		(t.Version != pending.Version && !(unknown && t.Version == pending.Version+1)) {
		return
	}
	stage := failed
	t.Problem = t.Stage + "_failed"
	switch {
	case unknown || timedOut:
		t.Problem = "interrupted"
		stage = interrupted
	case errors.Is(cause, domain.ErrCorrupt), errors.Is(cause, domain.ErrStale), errors.Is(cause, domain.ErrDenied):
		t.Problem = "integrity"
	default:
		// A terminal tool failure can retain its measured exit and log hash.
		// It can never contribute a successful receipt or a retry checkpoint.
		if t.Stage == building && failedTool(t, pending.Build) {
			t.Build = pending.Build
		}
		if t.Stage == verifying && failedTool(t, pending.QA) {
			t.QA = pending.QA
		}
	}
	_ = e.recordLocked(&t, "work_stopped", stage)
}

func failedTool(t Ticket, r *pilot.Receipt) bool {
	return t.Candidate != nil && r != nil && r.Exit != 0 && r.SHA == t.Candidate.Head &&
		r.Toolchain == t.Profile.Toolchain && r.DurationMS >= 0 && domain.Digest(r.CommandHash) && domain.Digest(r.LogDigest)
}

func (e *engine) develop(ctx context.Context, t *Ticket) error {
	if t.Profile != e.j.profile {
		return domain.ErrStale
	}
	if err := e.j.decision(e.j.db, *t, t.Approval, awaiting); err != nil {
		return err
	}
	r, err := t.verifyReview()
	if err != nil {
		return err
	}
	if _, err = object(e.j.db, t.Doc.Archive); err != nil {
		return err
	}
	// Development, build and QA all get distinct empty repositories.
	if t.Stage == developing {
		checkout, err := pilot.CheckoutLocal(ctx, e.work, r.plan)
		if err != nil {
			return err
		}
		candidate, patch := checkout.Candidate()
		if err = checkout.Close(); err != nil {
			return err
		}
		if candidate.Base != t.Profile.Base {
			return domain.ErrCorrupt
		}
		t.Candidate = &candidate
		if err = e.step(ctx, t, "candidate_recorded", building, patch); err != nil {
			return err
		}
	}
	if t.Candidate == nil || t.Candidate.Base != t.Profile.Base {
		return domain.ErrCorrupt
	}
	patch, err := object(e.j.db, t.Candidate.Diff)
	if err != nil {
		return err
	}
	if t.Stage == building {
		receipt, bin, err := e.build(ctx, *t, r)
		if err != nil {
			if receipt.SHA != "" && ctx.Err() == nil {
				t.Build = &receipt
			}
			return err
		}
		t.Build = &receipt
		t.Binary = domain.Hash(bin)
		if !validReceipt(*t, t.Build, 0) {
			return domain.ErrCorrupt
		}
		if err = e.step(ctx, t, "build_passed", verifying, bin); err != nil {
			return err
		}
	}
	if !validReceipt(*t, t.Build, 0) {
		return domain.ErrCorrupt
	}
	bin, err := object(e.j.db, t.Binary)
	if err != nil {
		return err
	}
	if t.Stage == verifying {
		fresh, err := pilot.CheckoutLocal(ctx, e.work, r.plan)
		if err != nil {
			return err
		}
		receipt, err := fresh.QA(ctx, *t.Candidate, r.item, r.doc.TestHash)
		closeErr := fresh.Close()
		if err != nil {
			if receipt.SHA != "" && ctx.Err() == nil {
				t.QA = &receipt
			}
			return err
		}
		if closeErr != nil {
			return closeErr
		}
		t.QA = &receipt
		if !validReceipt(*t, t.QA, 3) {
			return domain.ErrCorrupt
		}
		if err = e.step(ctx, t, "acceptance_passed", packing); err != nil {
			return err
		}
	}
	if t.Stage != packing {
		return domain.ErrStale
	}
	img, raw, err := e.image(ctx, *t, r)
	if err != nil {
		return err
	}
	if !img.bound(*t) {
		return domain.ErrCorrupt
	}
	t.Image = img
	service, serviceRaw, err := e.serviceImage(ctx, *t, r)
	if err != nil {
		return err
	}
	t.Service = service
	artifact, err := packageArtifact(*t, r, bin, patch)
	if err != nil {
		return err
	}
	t.Package = domain.Hash(artifact)
	t.Expires = time.Now().Add(reviewTTL).UnixMilli()
	return e.step(ctx, t, "archive_sealed", staged, artifact, raw, serviceRaw)
}

func (e *engine) build(ctx context.Context, t Ticket, r review) (pilot.Receipt, []byte, error) {
	fresh, err := pilot.CheckoutLocal(ctx, e.work, r.plan)
	if err != nil {
		return pilot.Receipt{}, nil, err
	}
	defer fresh.Close()
	if t.Candidate == nil {
		return pilot.Receipt{}, nil, domain.ErrCorrupt
	}
	return fresh.Build(ctx, *t.Candidate)
}
