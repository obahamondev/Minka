package localrun

import (
	"context"
	"errors"
	"net/http/httptest"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
)

func waitCommand(t Ticket) Command {
	a := cmd(t, "enqueue")
	a.Expires = t.Expires
	return a
}

func queueExec(t *testing.T, j *journal, actor string, a Command, at int64, want error) Ticket {
	t.Helper()
	_, ticket, err := j.execute(t.Context(), actor, a, at, true)
	if !errors.Is(err, want) {
		t.Fatalf("%s as %s got %v want %v", a.Action, actor, err, want)
	}
	return ticket
}
func queueHead(t *testing.T, j *journal, id string) Ticket {
	t.Helper()
	h, _, err := j.head(j.db, id)
	if err != nil {
		t.Fatal(err)
	}
	return h
}
func takeNext(t *testing.T, j *journal, at int64, expected string) Ticket {
	t.Helper()
	got, err := j.nextQueued(t.Context(), func() int64 { return at })
	if err != nil || got.ID != expected {
		t.Fatalf("dispatch got %s %v want %s", got.ID, err, expected)
	}
	if expected != "" && (got.Stage != developing || got.Attempt != 1 || j.decision(j.db, got, got.Approval, awaiting) != nil) {
		t.Fatal("unproven start")
	}
	return got
}
func TestQueueBoundedExplicitAndIdempotent(t *testing.T) {
	j := openTest(t, testRoot(t))
	at := time.Now().UnixMilli()
	var rows []Ticket
	for _, path := range []string{"/alpha", "/bravo", "/delta", "/echo", "/zulu"} {
		rows = append(rows, queueExec(t, j, creator, newCommand(t, j.profile, Draft{"Probe this path", path, "ok"}), at, nil))
	}
	one := rows[2]
	op := waitCommand(one)
	for _, name := range []string{"approve", "release", "retry"} {
		queueExec(t, j, reviewer, cmd(one, name), at, domain.ErrBusy)
	}
	if _, _, err := j.execute(t.Context(), reviewer, op, at, false); !errors.Is(err, domain.ErrStale) {
		t.Fatal("idle lane silently accepted a different action", err)
	}
	queueExec(t, j, creator, op, at, domain.ErrDenied)
	other := openTest(t, testRoot(t))
	queueExec(t, other, reviewer, op, at, domain.ErrDenied)
	for _, mutate := range []func(*Command){
		func(a *Command) { a.Expires++ }, func(a *Command) { a.Expires = 0 }, func(a *Command) { a.Version++ },
		func(a *Command) { a.Revision++ }, func(a *Command) { a.Manifest = rows[1].Doc.Manifest },
		func(a *Command) { a.Subject = rows[1].subject() }, func(a *Command) { a.Ticket = rows[1].ID },
	} {
		bad := op
		mutate(&bad)
		queueExec(t, j, reviewer, bad, at, domain.ErrStale)
	}
	queueExec(t, j, reviewer, op, one.Expires, domain.ErrStale)
	var wg sync.WaitGroup
	var replay atomic.Int32
	for range 2 {
		wg.Go(func() {
			r, _, err := j.execute(t.Context(), reviewer, op, at, true)
			if err != nil || r.ID != one.ID {
				t.Errorf("concurrent submit %v %v", r, err)
			}
			if r.Replay {
				replay.Add(1)
			}
		})
	}
	wg.Wait()
	if replay.Load() != 1 {
		t.Fatal("accepted the decision twice")
	}
	reused := op
	reused.Expires++
	queueExec(t, j, reviewer, reused, at, domain.ErrConflict)
	ids := []string{one.ID}
	for _, k := range []int{0, 3, 1} {
		got := queueExec(t, j, reviewer, waitCommand(rows[k]), at, nil)
		if got.Stage != queued || got.Attempt != 0 || got.Candidate != nil {
			t.Fatal("allocated work early")
		}
		ids = append(ids, got.ID)
	}
	queueExec(t, j, reviewer, waitCommand(rows[4]), at, domain.ErrBudget)
	e := &engine{j: j, notified: make(chan struct{})}
	snap, err := e.snapshot(t.Context())
	if err != nil || snap.QueueLimit != 4 || snap.QueueBlocked || !slices.Equal(snap.Queue, ids) {
		t.Fatal("wrong FIFO with tied clocks", snap.Queue, err)
	}
	first := takeNext(t, j, at+1, one.ID)
	if _, err = j.nextQueued(t.Context(), func() int64 { return at + 1 }); !errors.Is(err, domain.ErrBusy) {
		t.Fatal("second slot", err)
	}
	queueExec(t, j, creator, cmd(first, "cancel"), at+2, nil)
	second := takeNext(t, j, at+3, rows[0].ID)
	if second.Approval.Subject != rows[0].subject() || second.Approval.Subject == first.Approval.Subject || second.Release != nil {
		t.Fatal("decision crossed tickets or authorized release")
	}
	r, _, err := j.execute(t.Context(), reviewer, op, at+3, false)
	if err != nil || !r.Replay || queueHead(t, j, one.ID).Stage != canceled {
		t.Fatal("replay requeued a canceled ticket")
	}
}

func TestQueueWithdrawCancelRejectAndRevise(t *testing.T) {
	j := openTest(t, testRoot(t))
	at := time.Now().UnixMilli()
	for _, action := range []string{"withdraw", "cancel", "reject", "revise"} {
		before := queueExec(t, j, creator, newCommand(t, j.profile, sample), at, nil)
		admitted := queueExec(t, j, reviewer, waitCommand(before), at, nil)
		a := cmd(admitted, action)
		who, want := reviewer, awaiting
		switch action {
		case "withdraw":
			queueExec(t, j, creator, a, at, domain.ErrDenied)
		case "cancel":
			who, want = creator, canceled
		case "reject":
			a.Reason = "risk"
			want = rejected
		case "revise":
			who = creator
			other := newCommand(t, j.profile, Draft{"New version", "/new", "updated"})
			a.Draft, a.Preview = other.Draft, other.Preview
		}
		got := queueExec(t, j, who, a, at+1, nil)
		if got.Stage != want || got.Approval != nil || got.Attempt != 0 || got.Candidate != nil {
			t.Fatal(action, "retained execution authority")
		}
		if action == "revise" {
			if got.Revision != 2 || got.Doc.Manifest == before.Doc.Manifest {
				t.Fatal("no new manifest")
			}
		} else if got.Expires != before.Expires {
			t.Fatal("extended validity")
		}
		queueExec(t, j, reviewer, waitCommand(before), at+2, domain.ErrStale)
	}
	takeNext(t, j, at+3, "")
}

func TestQueueExpiryAtClaimAndChangedController(t *testing.T) {
	j := openTest(t, testRoot(t))
	at := time.Now().UnixMilli()
	add := func(when int64) Ticket {
		before := queueExec(t, j, creator, newCommand(t, j.profile, sample), when, nil)
		return queueExec(t, j, reviewer, waitCommand(before), when, nil)
	}
	first, second := add(at), add(at+1000)
	calls := 0
	claimed, err := j.nextQueued(t.Context(), func() int64 {
		calls++
		if calls == 1 {
			return first.Expires - 1
		}
		return first.Expires
	})
	if err != nil || claimed.ID != second.ID {
		t.Fatal("wrong claim at expiry", err)
	}
	expired := queueHead(t, j, first.ID)
	if expired.Stage != awaiting || expired.Approval != nil || expired.Expires != first.Expires || expired.Problem != "queue_expired" || expired.Attempt != 0 {
		t.Fatal("expired decision survived")
	}
	queueExec(t, j, creator, cmd(claimed, "cancel"), first.Expires, nil)
	last := add(first.Expires)
	j.profile.Operator = "updated-controller"
	takeNext(t, j, first.Expires+1, "")
	if h := queueHead(t, j, last.ID); h.Stage != awaiting || h.Approval != nil || h.Problem != "queue_changed" {
		t.Fatal("controller change did not invalidate pending approval")
	}
}

func TestQueueRestartBeforeAndAfterClaim(t *testing.T) {
	root := testRoot(t)
	j := openTest(t, root)
	at := time.Now().UnixMilli() - 1000
	before := queueExec(t, j, creator, newCommand(t, j.profile, sample), at, nil)
	op := waitCommand(before)
	queueExec(t, j, reviewer, op, at, nil)
	restart := func() {
		j.close()
		j = openTest(t, root)
		e := &engine{j: j, notified: make(chan struct{})}
		if err := e.recover(); err != nil {
			t.Fatal(err)
		}
	}
	restart()
	ctx, stop := context.WithCancel(t.Context())
	stop()
	e := &engine{j: j, notified: make(chan struct{}), lifetime: ctx}
	e.dispatchLocked()
	if e.busy != "" || e.queueBlocked || queueHead(t, j, before.ID).Stage != queued {
		t.Fatal("shutdown consumed the head")
	}
	takeNext(t, j, at+1, before.ID)
	restart()
	takeNext(t, j, time.Now().UnixMilli(), "")
	after := queueHead(t, j, before.ID)
	if after.Stage != interrupted || after.Attempt != 1 || after.Candidate != nil || after.Approval.Subject != before.subject() {
		t.Fatal("restart ran a second attempt")
	}
	if r, _, err := j.execute(t.Context(), reviewer, op, time.Now().UnixMilli(), false); err != nil || !r.Replay {
		t.Fatal("lost acknowledgement on restart")
	}
	if _, _, err := j.execute(t.Context(), reviewer, cmd(after, "retry"), time.Now().UnixMilli(), false); !errors.Is(err, domain.ErrDenied) {
		t.Fatal("reviewer retried")
	}
	for i := 2; i <= 3; i++ {
		_, result, err := j.execute(t.Context(), creator, cmd(after, "retry"), time.Now().UnixMilli(), false)
		if err != nil || result.Stage != developing || result.Attempt != i {
			t.Fatal("explicit retry lost checkpoint", err)
		}
		restart()
		after = queueHead(t, j, before.ID)
	}
	if _, _, err := j.execute(t.Context(), creator, cmd(after, "retry"), time.Now().UnixMilli(), false); !errors.Is(err, domain.ErrDenied) {
		t.Fatal("attempt limit bypassed")
	}
	evs, err := j.history(j.db, before.ID)
	starts := 0
	for _, ev := range evs {
		if ev.Action == "queue_started" {
			starts++
		}
	}
	if err != nil || starts != 1 {
		t.Fatal("duplicate automatic dispatch", err, starts)
	}
}

func TestQueueSourceFences(t *testing.T) {
	for _, action := range []string{"change", "revoke", "expire", "throttle"} {
		t.Run(action, func(t *testing.T) {
			j := openTest(t, testRoot(t))
			e := &engine{j: j, notified: make(chan struct{})}
			at := time.Now().UnixMilli()
			update := func(name string, version int) {
				_, err := e.sourceAction(t.Context(), creator, SourceCommand{nonce(), j.profile.Workspace, "synthetic", "github", version, name}, at)
				if err != nil {
					t.Fatal(name, err)
				}
			}
			update("connect", 0)
			s, err := j.source(j.db, "github", at)
			if err != nil {
				t.Fatal(err)
			}
			before := queueExec(t, j, creator, fromTicket(t, j, s, Ticket{}), at, nil)
			queueExec(t, j, reviewer, waitCommand(before), at, nil)
			update(action, s.Version)
			takeNext(t, j, at+1, "")
			h := queueHead(t, j, before.ID)
			if h.Stage != awaiting || h.Approval != nil || h.Attempt != 0 || h.Problem != "queue_source" {
				t.Fatal("source fence failed", h.Stage, h.Problem)
			}
		})
	}
}

func TestQueueTamperingPausesStarts(t *testing.T) {
	for _, what := range []string{"archive", "version", "actor", "approval"} {
		t.Run(what, func(t *testing.T) {
			j := openTest(t, testRoot(t))
			at := time.Now().UnixMilli() - 10
			before := queueExec(t, j, creator, newCommand(t, j.profile, sample), at, nil)
			h := queueExec(t, j, reviewer, waitCommand(before), at, nil)
			if what == "archive" {
				if _, err := j.db.Exec("UPDATE objects SET content=? WHERE digest=?", []byte("altered"), h.Doc.Archive); err != nil {
					t.Fatal(err)
				}
			} else {
				c, err := j.begin(t.Context(), h.ID, at)
				if err != nil {
					t.Fatal(err)
				}
				defer c.tx.Rollback()
				actor := reviewer
				switch what {
				case "actor":
					actor = creator
					h.Approval.Version++
				case "approval":
					h.Approval.Subject = domain.Hash(nil)
					h.Approval.Version++
				}
				if err = c.record(&h, actor, "spec_approved", queued); err != nil {
					t.Fatal(err)
				}
				if err = c.tx.Commit(); err != nil {
					t.Fatal(err)
				}
			}
			e := &engine{j: j, notified: make(chan struct{})}
			e.dispatchLocked()
			if !e.queueBlocked || e.busy != "" || queueHead(t, j, h.ID).Attempt != 0 {
				t.Fatal("unproven head was executed")
			}
		})
	}
}

func TestQueueLogoutRevokesOnlyPendingReviewerStarts(t *testing.T) {
	j := openTest(t, testRoot(t))
	e := &engine{j: j, notified: make(chan struct{})}
	wb := newWeb(e, nil, "127.0.0.1", nonce(), nonce())
	at := time.Now().UnixMilli() - 10
	first := queueExec(t, j, creator, newCommand(t, j.profile, sample), at, nil)
	second := queueExec(t, j, creator, newCommand(t, j.profile, sample), at, nil)
	queueExec(t, j, reviewer, waitCommand(first), at, nil)
	queueExec(t, j, reviewer, waitCommand(second), at, nil)
	for _, role := range []string{creator, reviewer} {
		s := session{Role: role, done: make(chan struct{})}
		wb.sessions[role] = s
		w := httptest.NewRecorder()
		wb.logout(w, role)
		if w.Code != 200 || len(wb.sessions) != 0 {
			t.Fatal("session retained")
		}
		select {
		case <-s.done:
		default:
			t.Fatal("stream retained")
		}
		for _, row := range []Ticket{first, second} {
			h := queueHead(t, j, row.ID)
			if role == creator && h.Stage != queued {
				t.Fatal("creator logout revoked a separate principal")
			}
			if role == reviewer && (h.Stage != awaiting || h.Approval != nil || h.Expires != row.Expires || h.Problem != "queue_withdrawn") {
				t.Fatal("logout failed to withdraw")
			}
		}
	}
	takeNext(t, j, at+40, "")
}
