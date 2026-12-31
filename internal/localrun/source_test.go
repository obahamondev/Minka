package localrun

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
)

func fromTicket(t *testing.T, j *journal, s Source, prior Ticket) Command {
	t.Helper()
	preview, err := s.Draft.fromSource(j.profile, s.Origin)
	if err != nil {
		t.Fatal(err)
	}
	c := Command{Workspace: j.profile.Workspace, Key: nonce(), Action: "create"}
	if prior.ID != "" {
		c = cmd(prior, "revise")
	}
	c.Draft, c.Origin, c.Preview = s.Draft, s.Origin, preview.Pin
	return c
}

func TestSyntheticGrantBoundReview(t *testing.T) {
	for _, m := range catalogs {
		t.Run(m.Provider, func(t *testing.T) {
			ctx := t.Context()
			root := testRoot(t)
			e := &engine{j: openTest(t, root), notified: make(chan struct{})}
			at := time.Now().UnixMilli()
			current := func() Source {
				t.Helper()
				s, err := e.j.source(e.j.db, m.Provider, at)
				if err != nil {
					t.Fatal(err)
				}
				return s
			}
			event := func(action string, want error) SourceResult {
				t.Helper()
				op := SourceCommand{nonce(), e.j.profile.Workspace, "synthetic", m.Provider, current().Version, action}
				at++
				x, err := e.sourceAction(ctx, creator, op, at)
				if !errors.Is(err, want) {
					t.Fatalf("%s got %v want %v", action, err, want)
				}
				if err == nil {
					y, replayErr := e.sourceAction(ctx, creator, op, at)
					if replayErr != nil || !y.Replay || x.Outcome != y.Outcome {
						t.Fatal("non-idempotent source request", replayErr)
					}
					op.Action = "another"
					if _, err = e.sourceAction(ctx, creator, op, at); !errors.Is(err, domain.ErrConflict) {
						t.Fatal("source key reused with different data")
					}
				}
				return x
			}
			act := func(actor string, a Command, want error) Ticket {
				t.Helper()
				at++
				_, r, err := e.j.execute(ctx, actor, a, at, false)
				if !errors.Is(err, want) {
					t.Fatalf("%s got %v want %v", a.Action, err, want)
				}
				return r
			}
			head := func() Ticket {
				t.Helper()
				r, _, err := e.j.head(e.j.db, "LAB-1")
				if err != nil {
					t.Fatal(err)
				}
				return r
			}
			for _, f := range []struct{ actor, workspace, mode string }{
				{reviewer, e.j.profile.Workspace, "synthetic"}, {creator, "foreign", "synthetic"}, {creator, e.j.profile.Workspace, "live"},
			} {
				if _, err := e.sourceAction(ctx, f.actor, SourceCommand{nonce(), f.workspace, f.mode, m.Provider, 0, "connect"}, at); !errors.Is(err, domain.ErrDenied) {
					t.Fatal("incorrect authority", err)
				}
			}
			event("connect", nil)
			preview := fromTicket(t, e.j, current(), Ticket{})
			event("change", nil)
			act(creator, preview, domain.ErrStale)
			event("deliver", nil)
			before, err := cursorOf(e.j.db)
			if err != nil {
				t.Fatal(err)
			}
			if event("deliver", nil).Outcome != "duplicate" {
				t.Fatal("duplicate webhook")
			}
			after, err := cursorOf(e.j.db)
			if err != nil || before != after || current().Hooks != 1 {
				t.Fatal("duplicate changed stream")
			}
			event("refresh", nil)
			s := current()
			a := fromTicket(t, e.j, s, Ticket{})
			bad := a
			forged := *a.Origin
			forged.Grant++
			bad.Origin = &forged
			act(creator, bad, domain.ErrStale)
			request := act(creator, a, nil)
			if request.Doc.Origin == nil || request.Doc.Origin.Content != s.Origin.Content {
				t.Fatal("missing origin")
			}
			a.Key = nonce()
			act(creator, a, domain.ErrConflict)
			bypass := fromTicket(t, e.j, current(), request)
			bypass.Origin = nil
			act(creator, bypass, domain.ErrDenied)
			stale := cmd(request, "approve")
			event("throttle", nil)
			act(reviewer, stale, domain.ErrWait)
			event("refresh", domain.ErrWait)
			at += 10000
			event("refresh", nil)
			event("change", nil)
			act(reviewer, stale, domain.ErrStale)
			if head().Stage != canceled || head().Problem != "source_changed" {
				t.Fatal("pending decision survived change")
			}
			latest := act(creator, fromTicket(t, e.j, current(), head()), nil)
			if latest.ID != request.ID || latest.Revision != 2 || latest.Doc.Manifest == request.Doc.Manifest {
				t.Fatal("mutable review")
			}
			event("expire", nil)
			if current().Access != "expired" {
				t.Fatal("expected expired access")
			}
			event("refresh", domain.ErrDenied)
			event("connect", nil)
			act(reviewer, cmd(latest, "approve"), domain.ErrStale)
			newer := act(creator, fromTicket(t, e.j, current(), head()), nil)
			if newer.Doc.Origin.Grant != latest.Doc.Origin.Grant+1 || newer.Doc.Manifest == latest.Doc.Manifest {
				t.Fatal("grant inherited prior authority")
			}
			approved := act(reviewer, cmd(newer, "approve"), nil)
			run, cancel := context.WithCancel(ctx)
			defer cancel()
			e.busy = approved.ID
			e.cancel = cancel
			event("revoke", nil)
			if run.Err() == nil || head().Stage != canceled {
				t.Fatal("active attempt not canceled")
			}
			if err = e.step(ctx, &approved, "late_build", building); !errors.Is(err, domain.ErrStale) {
				t.Fatal("late completion", err)
			}
			event("refresh", domain.ErrDenied)
			e.j.close()
			e.j = openTest(t, root)
			if head().Stage != canceled || current().Access != "revoked" || current().Ticket != request.ID {
				t.Fatal("state lost")
			}
			event("connect", nil)
			event("close", nil)
			if current().Origin.State != "closed" {
				t.Fatal("terminal state not mapped")
			}
			event("reopen", nil)
			at += sourceTTL.Milliseconds()
			event("refresh", domain.ErrDenied)
			if current().Access != "expired" {
				t.Fatal("operator lease did not expire")
			}
		})
	}
}
func TestConcurrentSourceImport(t *testing.T) {
	ctx := t.Context()
	e := &engine{j: openTest(t, testRoot(t)), notified: make(chan struct{})}
	at := time.Now().UnixMilli()
	a := SourceCommand{nonce(), e.j.profile.Workspace, "synthetic", "github", 0, "connect"}
	if _, err := e.sourceAction(ctx, creator, a, at); err != nil {
		t.Fatal(err)
	}
	s, err := e.j.source(e.j.db, "github", at)
	if err != nil {
		t.Fatal(err)
	}
	input := fromTicket(t, e.j, s, Ticket{})
	var wg sync.WaitGroup
	failures := make(chan error, 4)
	for n := 0; n < cap(failures); n++ {
		wg.Go(func() {
			op := input
			op.Key = nonce()
			_, _, err := e.j.execute(ctx, creator, op, at, false)
			failures <- err
		})
	}
	wg.Wait()
	close(failures)
	wins := 0
	for err := range failures {
		if err == nil {
			wins++
		} else if !errors.Is(err, domain.ErrConflict) {
			t.Fatal(err)
		}
	}
	snap, err := e.snapshot(ctx)
	if err != nil || wins != 1 || snap.Sequence != 4 || len(snap.Tickets) != 1 || snap.Sources[0].Ticket != "LAB-1" {
		t.Fatal("concurrent import", wins, err)
	}
}
func TestCorruptImportRejectedAtRestart(t *testing.T) {
	root := testRoot(t)
	ctx := t.Context()
	j := openTest(t, root)
	e := &engine{j: j, notified: make(chan struct{})}
	at := time.Now().UnixMilli()
	if _, err := e.sourceAction(ctx, creator, SourceCommand{nonce(), j.profile.Workspace, "synthetic", "github", 0, "connect"}, at); err != nil {
		t.Fatal(err)
	}
	s, err := j.source(j.db, "github", at)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = j.execute(ctx, creator, fromTicket(t, j, s, Ticket{}), at, false); err != nil {
		t.Fatal(err)
	}
	if _, err = j.db.Exec("DELETE FROM source_imports"); err != nil {
		t.Fatal(err)
	}
	j.close()
	if invalid, err := openJournal(root, testProfile.Operator, testProfile.Base); !errors.Is(err, domain.ErrCorrupt) {
		if invalid != nil {
			invalid.close()
		}
		t.Fatal("missing binding survived restart", err)
	}
}
