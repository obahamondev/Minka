package localrun

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/pilot"
)

func waitFor(t *testing.T, e *engine, id, stage string) Ticket {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), workTTL+10*time.Second)
	defer cancel()
	for {
		e.mu.Lock()
		changed := e.notified
		ticket, _, err := e.j.head(e.j.db, id)
		ready := ticket.Stage == stage && (stage == live || e.busy == "")
		e.mu.Unlock()
		if err != nil {
			t.Fatal(err)
		}
		if ready {
			return ticket
		}
		if ticket.Stage == failed || ticket.Stage == uncertain || ticket.Stage == interrupted || ticket.Stage == stopped && stage == live {
			t.Fatalf("wanted %s, reached %s (%s)", stage, ticket.Stage, ticket.Problem)
		}
		select {
		case <-ctx.Done():
			t.Fatalf("timeout at %s waiting for %s", ticket.Stage, stage)
		case <-changed:
		}
	}
}

func TestRealLocalLifecycle(t *testing.T) {
	if testing.Short() {
		t.Skip("real offline Go build, test and bounded local process")
	}
	root := testRoot(t)
	ctx := t.Context()
	controllerSHA, output := imageRun(t)
	e, err := openEngine(ctx, root, controllerSHA)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if e != nil {
			e.close()
		}
	}()
	act := func(who string, a Command) Result {
		t.Helper()
		result, err := e.submit(ctx, who, a)
		if err != nil {
			t.Fatalf("%s: %v", a.Action, err)
		}
		return result
	}
	in := newCommand(t, e.j.profile, sample)
	id := act(creator, in).ID
	spec := waitFor(t, e, id, awaiting)
	// A power loss after the approval transaction but before the first job.
	approval := cmd(spec, "approve")
	_, abandoned, err := e.j.execute(ctx, reviewer, approval, time.Now().UnixMilli(), false)
	if err != nil {
		t.Fatal(err)
	}
	e.close()
	e, err = openEngine(ctx, root, controllerSHA)
	if err != nil {
		t.Fatal(err)
	}
	interruptedTicket := waitFor(t, e, id, interrupted)
	if !act(reviewer, approval).Replay || !act(creator, in).Replay {
		t.Fatal("lost reply was not reconciled")
	}
	if err = e.step(ctx, &abandoned, "late_candidate", building); !errors.Is(err, domain.ErrStale) {
		t.Fatal("stale attempt could write", err)
	}
	act(creator, cmd(interruptedTicket, "retry"))
	done := waitFor(t, e, id, staged)
	if done.Approval == nil || done.Attempt != 2 || done.Candidate == nil || !validReceipt(done, done.Build, 0) || !validReceipt(done, done.QA, 3) || !domain.Digest(done.Package) {
		t.Fatal("incomplete proof")
	}
	t.Logf("candidate %s, build %d ms, QA %d ms, %d passed, package %s", done.Candidate.Head, done.Build.DurationMS, done.QA.DurationMS, done.QA.Passed, done.Package)
	checkValidation(t, e, done, output)
	beforePlan := assertCloudExport(t, e.j, done)
	if _, err = e.submit(ctx, creator, cmd(done, "release")); !errors.Is(err, domain.ErrDenied) {
		t.Fatal("creator release", err)
	}
	wrong := cmd(done, "release")
	wrong.Subject = spec.subject()
	if _, err = e.submit(ctx, reviewer, wrong); !errors.Is(err, domain.ErrStale) {
		t.Fatal("reused design approval", err)
	}
	launch := cmd(done, "release")
	act(reviewer, launch)
	current := waitFor(t, e, id, live)
	if len(current.Launch.Checks) != 3 || !loopback(current.Launch.Address) || current.Launch.Closed {
		t.Fatal("bad launch proof")
	}
	if !act(reviewer, launch).Replay {
		t.Fatal("duplicate launch")
	}
	client := &http.Client{Timeout: time.Second, Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}
	resp, err := client.Get("http://" + current.Launch.Address + sample.Path)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || resp.StatusCode != 200 || strings.TrimSpace(string(body)) != "{\"status\":\"healthy\"}" {
		t.Fatal("independent HTTP probe", err)
	}
	act(creator, cmd(current, "rollback"))
	after := waitFor(t, e, id, stopped)
	if !after.Launch.Closed || !closed(current.Launch.Address) || after.Problem != "" {
		t.Fatalf("closure missing %s", after.Problem)
	}
	if !act(reviewer, launch).Replay {
		t.Fatal("reused release after rollback")
	}
	if x, _, err := e.j.head(e.j.db, id); err != nil || x.Stage != stopped {
		t.Fatal("inconsistent state", err)
	}
	if err = e.j.audit(); err != nil {
		t.Fatal(err)
	}
	if _, err = e.j.download(ctx, id, after.Version, after.subject(), "evidence.json"); err != nil {
		t.Fatal("closed service receipt", err)
	}
	if bytes.Equal(beforePlan, assertCloudExport(t, e.j, after)) || !bytes.Equal(beforePlan, assertCloudExport(t, e.j, done)) {
		t.Fatal("review is not pinned to the immutable version")
	}
	modified := *after.Release
	modified.At++
	if !errors.Is(e.j.decision(e.j.db, after, &modified, staged), domain.ErrCorrupt) {
		t.Fatal("release time diverged from the event")
	}
	var out bytes.Buffer
	if err = e.presentationReceipt(ctx, &out, "WebKit stopped at revoked\n"); !errors.Is(err, domain.ErrDenied) || out.Len() > 0 {
		t.Fatal("incomplete native rehearsal emitted a result", err)
	}
	if err = e.presentationReceipt(ctx, &out, "WebKit native checks passed = 31\n"); err != nil || !strings.Contains(out.String(), done.Package) || strings.Contains(out.String(), current.Launch.Address) {
		t.Fatal("inconsistent presentation proof", err)
	}
}
func TestPortReusedNeverClaimsClosure(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if closed(ln.Addr().String()) || closed("localhost:8443") || closed("0.0.0.0:4321") || closed("127.0.0.1:80") {
		t.Fatal("false closure")
	}
}

func TestInterruptedWriteReconcilesOnlyCommittedObjects(t *testing.T) {
	for _, persisted := range []bool{false, true} {
		name := "before_commit"
		if persisted {
			name = "lost_ack"
		}
		t.Run(name, func(t *testing.T) {
			root := testRoot(t)
			e := &engine{j: openTest(t, root), notified: make(chan struct{})}
			apply := func(actor string, a Command) Ticket {
				t.Helper()
				_, got, err := e.j.execute(t.Context(), actor, a, time.Now().UnixMilli(), false)
				if err != nil {
					t.Fatal(a.Action, err)
				}
				return got
			}
			draft := apply(creator, newCommand(t, e.j.profile, sample))
			pending := apply(reviewer, cmd(draft, "approve"))
			patch := []byte("synthetic checkpoint")
			pending.Candidate = &pilot.Candidate{Base: pending.Profile.Base, Head: strings.Repeat("b", 40), Diff: domain.Hash(patch)}
			if persisted {
				saved := pending
				if err := e.step(t.Context(), &saved, "candidate_recorded", building, patch); err != nil {
					t.Fatal(err)
				}
				e.stopWork(pending, domain.ErrUnknown, false)
			} else {
				canceledContext, cancel := context.WithCancel(t.Context())
				cancel()
				if err := e.step(canceledContext, &pending, "candidate_recorded", building, patch); !errors.Is(err, context.Canceled) {
					t.Fatal("pending commit escaped cancellation", err)
				}
				e.stopWork(pending, context.Canceled, true)
			}
			e.j.close()
			e.j = openTest(t, root)
			current, _, err := e.j.head(e.j.db, pending.ID)
			if err != nil || current.Stage != interrupted || (current.Candidate != nil) != persisted {
				t.Fatal("unconfirmed state survived restart", current.Stage, err)
			}
			if _, err = object(e.j.db, pending.Candidate.Diff); (err == nil) != persisted {
				t.Fatal("snapshot and object disagree")
			}
			retry := apply(creator, cmd(current, "retry"))
			if retry.Attempt != 2 || persisted && retry.Stage != building || !persisted && retry.Stage != developing {
				t.Fatal("wrong checkpoint", retry.Stage)
			}
			e.stopWork(pending, domain.ErrUnknown, true)
			withdrawn := apply(creator, cmd(retry, "cancel"))
			e.stopWork(retry, context.Canceled, true)
			if final, _, err := e.j.head(e.j.db, pending.ID); err != nil || final.Stage != canceled || final.Version != withdrawn.Version {
				t.Fatal("stop overwrote cancellation", err)
			}
		})
	}
}
