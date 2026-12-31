package awstarget

import (
	"context"
	"crypto/ed25519"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/obahamondev/Minka/internal/domain"
)

func (a *rehearsal) reject(verb string, x firstEvidence) {
	a.t.Helper()
	raw, e := a.message(verb, x)
	if _, err := a.j.commit(a.t.Context(), a.s.Tip, raw, e); err == nil {
		a.t.Fatalf("accepted %s for %s", verb, a.s.Next)
	}
	s, err := a.j.replay(a.t.Context(), a.j.db, a.s.Tip)
	if err != nil || s != a.s {
		a.t.Fatal("denial mutated state")
	}
}

func TestFirstUsePlanDenials(t *testing.T) {
	a := setupFirst(t, firstECS)
	pub := a.x.publisher
	for _, tc := range []string{"broad", "swap-evidence", "same-person", "same-key", "check-is-service", "fake-spend", "stale", "stop-before-alarm", "shared-timer", "quote-too-short", "history", "other-mode", "wrong-workflow", "wrong-revision", "wrong-origin", "cost", "real-account", "alter-layer", "wrong-target"} {
		t.Run(tc, func(t *testing.T) {
			s, k, b, raw := pub, a.j.keys, a.b, slices.Clone(a.x.raw)
			mode := firstECS
			g := &s.Grant
			resign := true
			switch tc {
			case "broad":
				g.Identity.Role = "arn:aws:iam::000000000000:role/AccountFullAccessRole"
			case "swap-evidence":
				g.Identity.SBOM = domain.Key("other")
			case "same-person":
				g.Review.RequestedBy = g.Review.ApprovedBy
			case "same-key":
				k.observer = k.review
			case "check-is-service":
				g.Review.CheckDigest = s.Scan.Target
			case "fake-spend":
				g.Identity.SpendHold = ""
			case "stale":
				g.Review.Expires = a.now
			case "stop-before-alarm":
				g.Review.StopBy = g.Review.ApprovedAt + 600
			case "shared-timer":
				k.registryExpiry = k.safety
			case "quote-too-short":
				g.Review.QuoteExpires = a.now + 1000
			case "history":
				s.Scan.Archive = LabArchive
			case "other-mode":
				mode = firstECR
			case "wrong-workflow":
				g.Identity.Ref = "refs/heads/main"
			case "wrong-revision":
				g.Identity.Revision++
				resign = false
			case "wrong-origin":
				g.Identity.Issuer = "https://example.invalid"
			case "cost":
				v := int64(250001)
				g.Review.LimitMicros = &v
			case "real-account":
				s.Registry.Account = "111111111111"
			case "alter-layer":
				raw[420] ^= 1
			case "wrong-target":
				b.Revision += "1"
			}
			if resign {
				a.x.w.sign(g, publishBundle)
			}
			if _, e := prepareInitial(mode, s, raw, a.x.sbom, &b, k); e == nil {
				t.Fatal("accepted")
			}
		})
	}
}

func TestFirstUseIsolation(t *testing.T) {
	a := setupFirst(t, firstECR)
	raw, e := a.message("reserve", firstEvidence{})
	for _, defect := range []string{"actor", "role", "plan", "verb", "witness", "stale"} {
		t.Run(defect, func(t *testing.T) {
			m := e
			switch defect {
			case "actor":
				m.Actor = ed25519.Sign(a.key[string(a.j.keys.observer)], []byte(m.Request.subject()))
			case "role":
				m.Request.Role = "arn:aws:iam::000000000000:role/AccountFullAccessRole"
				m = a.sign(m.Request)
			case "plan":
				m.Request.Plan = domain.Key("other")
				m = a.sign(m.Request)
			case "verb":
				m.Request.Verb = "rollback"
				m = a.sign(m.Request)
			case "witness":
				m.Witness = m.Actor
			case "stale":
				m.Request.At -= 15
				m = a.sign(m.Request)
			}
			if _, err := a.j.commit(t.Context(), a.s.Tip, raw, m); err == nil {
				t.Fatal("invalid witness accepted")
			}
		})
	}
	errs := make(chan error, 2)
	tip := a.s.Tip
	for i := 0; i < 2; i++ {
		go func() { _, err := a.j.commit(t.Context(), tip, raw, e); errs <- err }()
	}
	one, two := <-errs, <-errs
	if (one == nil) == (two == nil) {
		t.Fatal("reservations", one, two)
	}
	a.s = initialState{Next: "arm", At: a.now, Pending: e.digest(), Tip: e.digest(), Seq: 1}
	a.resume()
	// Conflicting independent plan for the same scoped registry is fenced.
	other := *a.j
	other.p.Fence++
	x := *a
	x.j = &other
	x.s = initialState{Next: "arm", Tip: other.p.subject()}
	id, m := x.message("reserve", firstEvidence{})
	if _, err := other.commit(t.Context(), x.s.Tip, id, m); !errors.Is(err, domain.ErrBusy) {
		t.Fatal("slot", err)
	}
	a.step("observe", a.read())
	// A new event with the same authentic token still cannot consume it twice.
	reused, err := a.j.request(a.s, "reserve", raw, firstEvidence{}, a.sts("provision"))
	if err == nil {
		t.Fatal("token for guard crossed provision", reused)
	}
	a.advance()
	repeated := a.nonce + 1
	a.advance()
	if a.s.Next != "drop-digest" {
		t.Fatal("unexpected ECR state")
	}
	a.reserve()
	a.nonce = repeated // re-use the exact observer jti used for the publish readback
	a.reject("observe", a.read())
	if _, err = a.j.db.Exec("UPDATE minka_first_event_v1 SET payload=? WHERE seq=1", []byte("{}")); err != nil {
		t.Fatal(err)
	}
	if _, err = a.j.replay(t.Context(), a.j.db, a.s.Tip); !errors.Is(err, domain.ErrCorrupt) {
		t.Fatal("tampering", err)
	}
}

func TestFirstUseCompensation(t *testing.T) {
	a := setupFirst(t, firstECS)
	a.until("start")
	for _, defect := range []string{"role", "public", "rollback", "drift", "residual", "digest"} {
		t.Run(defect, func(t *testing.T) {
			phase := "zero"
			if defect == "digest" {
				phase = "start"
			}
			if _, err := a.j.p.inspectInitial(t.Context(), a.targets(phase, defect), a.b, phase); err == nil {
				t.Fatal("bad SDK observation accepted")
			}
		})
	}
	a.advance()
	a.reserve()
	y := a.read()
	wrong := y
	wrong.Health.Checks[1].Status = 200
	a.reject("observe", wrong)
	wrong = y
	wrong.Health.Challenge = domain.Key("prior")
	a.reject("observe", wrong)
	wrong = y
	wrong.TaskSet = domain.Key("different")
	a.reject("observe", wrong)
	y.Observation = "unhealthy"
	y.Health = ProbeReport{}
	y.Running = 0
	y.Desired = 0
	y.Targets = 0
	a.step("observe", y)
	if a.s.Next != "stop" || a.s.Verified {
		t.Fatal("rollback instead of stop")
	}
	a.revoked = true
	a.reserve()
	if _, _, err := a.j.p.drained(t.Context(), a.targets("stop", "residual"), a.b, []string{a.taskID()}); err == nil {
		t.Fatal("residual task")
	}
	stopped := a.read()
	foreign := stopped
	foreign.TaskSet = domain.Key("different")
	a.reject("observe", foreign)
	bad := stopped
	bad.Stop.TaskSet = bad.TaskSet
	a.reject("observe", bad)
	a.step("observe", stopped)
	a.until("drop-digest")
	a.reserve()
	x := a.read()
	for _, edit := range []func(*firstEvidence){func(v *firstEvidence) { v.Foreign = 1 }, func(v *firstEvidence) { v.Manifest = domain.Key("unrelated") }, func(v *firstEvidence) { v.Remaining = 1 }, func(v *firstEvidence) { v.ReadCount = 1 }, func(v *firstEvidence) { v.Resource += "2" }} {
		changed := x
		edit(&changed)
		a.reject("observe", changed)
	}
	a.step("observe", x)
	a.until("retire")
	raw, ev := a.message("reserve", firstEvidence{})
	ev.Actor = ed25519.Sign(a.key[string(a.j.keys.safety)], []byte(ev.Request.subject()))
	ev.Witness = ed25519.Sign(a.x.w.inspector, []byte(domain.Key("minka.first.attest.v1", ev.Request.subject(), ev.Actor)))
	if _, err := a.j.commit(t.Context(), a.s.Tip, raw, ev); err == nil {
		t.Fatal("safety custodian self-retired")
	}
	a.until("")
	if a.s.Result != "compensated" || !a.s.Stopped || !a.s.Failed || a.s.Verified {
		t.Fatal("false success")
	}
	a.emit("bad-health")
	t.Log("unhealthy first deployment -> stop -> cleanup -> separate retirement, no rollback")
}

func TestFirstUseDeadlines(t *testing.T) {
	for _, scenario := range []string{"lost-start", "no-tasks", "revoked", "unknown-registry", "late-stop", "excess", "stale-fence", "expense-unknown"} {
		t.Run(scenario, func(t *testing.T) {
			a := setupFirst(t, firstECS)
			want := "compensated"
			switch scenario {
			case "lost-start":
				a.until("start")
				a.reserve()
				a.resume()
				a.revoked = true
				a.step("abort", firstEvidence{})
				if a.s.Next != "stop" {
					t.Fatal("uncertain start needs drain")
				}
			case "no-tasks":
				a.until("start")
				a.reserve()
				x := a.read()
				x.Starts = 0
				x.Running = 0
				x.Desired = 0
				x.Targets = 0
				x.TaskSet = ""
				x.Observation = "no-start"
				a.step("observe", x)
				a.reserve()
				y := firstEvidence{Observation: "drained-no-starts", Manifest: a.j.p.Service.Manifest, ReadCount: 2, Resource: a.j.p.Workload, Reads: domain.Key("empty-twice"), Prior: a.s.Tip}
				a.step("observe", y)
			case "revoked":
				a.until("start")
				a.revoked = true
				a.reject("reserve", firstEvidence{})
				a.step("abort", firstEvidence{})
				if a.s.Next != "drop-service" {
					t.Fatal("wrong unwind")
				}
			case "unknown-registry":
				a.advance()
				a.reserve()
				a.reject("abort", firstEvidence{})
				x := a.read()
				x.NotCreated = true
				x.Observation = "terminal-absent"
				a.step("observe", x)
				if a.s.Next != "retire" {
					t.Fatal("unsafe deletion")
				}
			case "late-stop":
				a.until("stop")
				a.now = a.j.p.StopBy + 1
				a.reserve()
				// Late evidence stays an incident. Resolve with a signed, independently
				// verified readback in the synthetic clock, never overwrite the deadline.
				x := a.readForLateStop([]string{a.taskID()})
				a.step("observe", x)
				want = "incident"
			case "excess", "expense-unknown":
				a.until("cost")
				a.reserve()
				x := a.read()
				if scenario == "expense-unknown" {
					missing := x
					missing.MeasuredMicros = 0
					missing.Settlement = ""
					a.reject("observe", missing)
					missing.Settlement = a.j.p.Quote
					a.reject("observe", missing)
					x.MeasuredMicros = -1
					a.reject("observe", x)
					x.MeasuredMicros = 1
					want = "rehearsal-clean"
				} else {
					x.MeasuredMicros = a.j.p.Cap + 1
					want = "incident"
				}
				a.step("observe", x)
			case "stale-fence":
				a.until("start")
				a.j.live = func(context.Context, initialPlan) error { a.now = a.j.p.Until; return nil }
				a.reject("reserve", firstEvidence{})
				a.step("abort", firstEvidence{})
			}
			a.until("")
			if a.s.Result != want || strings.Contains(strings.Join(a.actions, " "), "rollback") {
				t.Fatal("unexpected", a.s.Result)
			}
		})
	}
}

func (a *rehearsal) readForLateStop(known []string) firstEvidence {
	x := firstEvidence{Reads: domain.Key("signed-late-report"), Prior: a.s.Tip, ReadCount: 2, Resource: a.j.p.Workload, Manifest: a.j.p.Service.Manifest, TaskSet: initialTaskIDs(known), Starts: len(known), Observation: "drained"}
	x.Stop = ServiceStop{Binding: x.Resource, Digest: x.Manifest, Tasks: x.Starts, TaskSet: domain.Key(map[string]int64{known[0]: a.now - 1}), Observed: a.now, State: "service_stopped"}
	x.Stop.Proof = domain.Key("minka.aws.test-stop.v1", x.Stop)
	return x
}

func TestFirstUseRejectsAdoption(t *testing.T) {
	a := setupFirst(t, firstECR)
	if _, e := a.x.submit(t); e != nil {
		t.Fatal(e)
	}
	a.reject("reserve", firstEvidence{})
	b := setupFirst(t, firstECR)
	b.until("publish")
	b.reserve()
	if _, e := b.upload(); e != nil {
		t.Fatal(e)
	}
	// A second negative acknowledgement cannot conceal an actual publish.
	x := firstEvidence{Reads: domain.Key("absent"), Prior: b.s.Tip, Resource: b.j.p.resource("publish"), ReadCount: 2, Observation: "terminal-absent", NotCreated: true}
	b.reject("observe", x)
	b.step("observe", b.read())
	b.until("")
	if b.s.Result != "rehearsal-clean" {
		t.Fatal("no reconciliation")
	}
}

func TestFirstUsePublisherFence(t *testing.T) {
	a := setupFirst(t, firstECR)
	deny := func(n int) {
		t.Helper()
		if _, e := a.upload(); e == nil || len(a.x.mr.attempts) != n {
			t.Fatalf("escaped fence, writes %d", len(a.x.mr.attempts))
		}
	}
	deny(0)
	a.until("publish")
	deny(0)
	a.reserve()
	a.x.mr.fail = "revoked"
	a.x.mr.revoked = func() { a.revoked = true }
	deny(1)
	a.resume()
	deny(1)
	x := firstEvidence{Observation: "terminal-absent", Reads: domain.Key("manifest-absent"), Resource: a.j.p.resource("publish"), Prior: a.s.Tip, NotCreated: true, ReadCount: 2}
	a.reject("observe", x)
	a.reject("reserve", firstEvidence{})
	a.emit("revoked-pending-reconciliation")
	t.Log("revoked after first upload call; no layer replay or claimed cleanup after restart")
}
