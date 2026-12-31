package awstarget

import (
	"crypto/ed25519"
	"errors"
	"net/http"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	et "github.com/aws/aws-sdk-go-v2/service/ecr/types"
	"github.com/obahamondev/Minka/internal/domain"
)

type expiryLab struct {
	*registryLab
	slow bool
}

func (*expiryLab) registryRehearsalOnly() {}
func (l *expiryLab) Do(req *http.Request) (*http.Response, error) {
	if l.slow {
		l.a.now++
	}
	return l.send(req)
}
func (a *rehearsal) purge() initialEvent {
	p, s := a.j.p, a.s
	x := firstEvidence{RepositoryID: s.RegistryID, Reads: s.PublishReads, ReadCount: 2, Prior: s.Tip, Resource: p.resource("drop-digest"), Observation: "deadline-sole-same-instance", Manifest: p.Service.Manifest}
	return a.sign(initialRequest{Plan: p.subject(), Previous: s.Tip, Action: s.Next, Verb: "deadline-purge", At: a.now, Claim: p.purgeClaim(), Role: registryExpiryRole, Evidence: x})
}
func (l *expiryLab) witness(state string) {
	a := l.a
	t := a.t
	t.Helper()
	inv, err := a.j.p.repoSnapshot(t.Context(), ecr.NewFromConfig(config(l.send)), state)
	if err != nil {
		t.Fatal(state, err)
	}
	x := a.read()
	x.Reads = inv.Reads
	x.RepositoryID = inv.Identity
	a.step("observe", x)
}
func expirySetup(t *testing.T) *expiryLab {
	t.Helper()
	a := setupFirst(t, firstECR)
	lab := &expiryLab{registryLab: &registryLab{a: a, exists: true}}
	a.advance()
	a.reserve()
	lab.witness("empty")
	a.reserve()
	if _, err := a.upload(); err != nil {
		t.Fatal(err)
	}
	lab.witness("sole")
	if a.s.Next != "drop-digest" || !a.s.Image {
		t.Fatal("precondition")
	}
	return lab
}

func TestFirstUseRegistryExpiry(t *testing.T) {
	lab := expirySetup(t)
	a := lab.a
	p := a.j.p
	if p.ownership()["GuardVersion"] != registryExpiryFunction {
		t.Fatal("ECS guard reused")
	}
	deny := func(t *testing.T, name string, e initialEvent) {
		t.Helper()
		if result, err := a.j.recordRegistryDeadline(t.Context(), a.s.Tip, e, lab); err == nil || result != (registryExpiryPreview{}) {
			t.Fatal("unsafe purge", name)
		}
		if s, err := a.j.replay(t.Context(), a.j.db, a.s.Tip); err != nil || s != a.s || lab.removed != 0 {
			t.Fatal("denial changed journal or image", name)
		}
	}
	a.now = p.From + 599
	deny(t, "early", a.purge())
	a.now = p.From + 840
	deny(t, "late", a.purge())
	a.now = p.From + 600
	a.revoked = true
	a.resume()
	e := a.purge()
	if _, err := a.j.commit(t.Context(), a.s.Tip, nil, e); err == nil {
		t.Fatal("controller acted as timer")
	}
	if _, err := a.j.recordDeadline(t.Context(), a.s.Tip, e); err == nil {
		t.Fatal("wrong branch")
	}
	if _, err := a.j.recordRegistryDeadline(t.Context(), a.s.Tip, e, nil); err == nil {
		t.Fatal("no independent inventory")
	}
	for _, defect := range []string{"head", "role", "claim", "digest", "resource", "proof", "read-count", "witness", "time", "ecs", "session", "signer", "replacement-id"} {
		t.Run(defect, func(t *testing.T) {
			r := e.Request
			switch defect {
			case "head":
				r.Previous = domain.Key("other")
			case "role":
				r.Role = firstTimerRole
			case "claim":
				r.Claim = p.timerClaim()
			case "digest":
				r.Evidence.Manifest = domain.Key("unrelated")
			case "resource":
				r.Evidence.Resource += "-extra"
			case "proof":
				r.Evidence.Reads = domain.Key("forged")
			case "read-count":
				r.Evidence.ReadCount = 1
			case "time":
				r.At = a.now + 1
			case "ecs":
				r.Action = "stop"
			case "session":
				r.Session.Checked = a.now
			case "replacement-id":
				r.Evidence.RepositoryID = domain.Key("new")
			}
			ev := a.sign(r)
			if defect == "witness" {
				ev.Witness = ev.Actor
			}
			if defect == "signer" {
				ev.Actor = ed25519.Sign(a.key[string(a.j.keys.safety)], []byte(r.subject()))
				ev.Witness = ed25519.Sign(a.x.w.inspector, []byte(domain.Key("minka.first.attest.v1", r.subject(), ev.Actor)))
			}
			deny(t, defect, ev)
		})
	}
	for _, d := range []string{"owner", "guard", "mutable", "denied", "duplicate", "archived", "extra-tag", "paged", "replaced", "replacement", "changed-bytes", "missing-bytes", "same-tag-new-push"} {
		t.Run("read-"+d, func(t *testing.T) { lab.defect = d; deny(t, d, e) })
	}
	lab.defect = ""
	lab.slow = true
	deny(t, "spent challenge", e)
	lab.slow = false
	// The secondary alarm can take ownership only if no demand was recorded.
	a.now = p.From + 720
	e = a.purge()
	lab.reads = 0
	lab.defect = "scan-finished"
	cmd, err := a.j.recordRegistryDeadline(t.Context(), a.s.Tip, e, lab)
	if err != nil || cmd.RepositoryARN != initialRepoARN || cmd.Digest != p.Service.Manifest || cmd.Receipt != e.digest() || cmd.RecheckBy != a.now+5 || lab.reads != 2 {
		t.Fatal("expiry reservation", err, lab.reads)
	}
	a.s, err = a.j.replay(t.Context(), a.j.db, cmd.Receipt)
	if err != nil || !a.s.Failed || a.s.Pending == "" || a.s.Verified {
		t.Fatal("missing reservation", err)
	}
	// The wire operation lives exclusively in tests. Simulate loss of the
	// delete response after the server committed it; never resend it.
	cl := ecr.NewFromConfig(config(lab.send))
	_, err = cl.BatchDeleteImage(t.Context(), &ecr.BatchDeleteImageInput{RegistryId: aws.String(trialAccount), RepositoryName: aws.String(initialRepoName), ImageIds: []et.ImageIdentifier{{ImageDigest: &cmd.Digest}}}, singleRequest)
	if !errors.Is(err, domain.ErrUnknown) || lab.removed != 1 {
		t.Fatal(err, lab.removed)
	}
	a.resume()
	if _, err := a.j.recordRegistryDeadline(t.Context(), a.s.Tip, a.purge(), lab); err == nil {
		t.Fatal("second purge")
	}
	a.reject("reserve", firstEvidence{})
	wrong := a.read()
	wrong.RepositoryID = domain.Key("changed")
	a.reject("observe", wrong)
	lab.witness("empty")
	if a.s.Next != "drop-registry" || !a.s.Registry || !a.s.Guard {
		t.Fatal("unverified resources disappeared")
	}
	if _, err := a.j.recordRegistryDeadline(t.Context(), a.s.Tip, a.purge(), lab); err == nil {
		t.Fatal("timer removed repository")
	}
	a.reserve()
	lab.exists = false // separate, simulated stack teardown after a complete empty inventory
	lab.witness("absent")
	a.until("")
	if a.s.Result != "compensated" || a.s.Guard || a.s.Verified || lab.removed != 1 {
		t.Fatal(a.s.Result, lab.removed)
	}
	a.emit("registry-expiry-lost-ack")
}

func TestFirstUseRegistryExpiryBoundaries(t *testing.T) {
	for _, name := range []string{"pending-normal", "missing-publisher", "ambiguous-publish", "ecs", "not-created", "slot-lost", "late-cleanup"} {
		t.Run(name, func(t *testing.T) {
			var a *rehearsal
			var lab *expiryLab
			switch name {
			case "ecs":
				a = setupFirst(t, firstECS)
				a.until("drop-digest")
			case "ambiguous-publish":
				a = setupFirst(t, firstECR)
				a.until("publish")
				a.reserve()
				if _, err := a.upload(); err != nil {
					t.Fatal(err)
				}
			case "not-created":
				a = setupFirst(t, firstECR)
				a.advance()
			default:
				lab = expirySetup(t)
				a = lab.a
			}
			if lab == nil {
				lab = &expiryLab{registryLab: &registryLab{a: a, exists: true}}
			}
			switch name {
			case "pending-normal":
				a.reserve()
			case "missing-publisher":
				if _, err := a.j.db.Exec("DELETE FROM minka_delivery_v1 WHERE step='registry-verified'"); err != nil {
					t.Fatal(err)
				}
			case "slot-lost":
				if _, err := a.j.db.Exec("DELETE FROM minka_first_slot_v1"); err != nil {
					t.Fatal(err)
				}
			case "late-cleanup":
				a.now = a.j.p.StopBy + 1
				a.until("")
				if a.s.Result != "incident" || !a.s.Incident {
					t.Fatal("late registry digest retirement hidden")
				}
				return
			}
			a.now = a.j.p.From + 600
			if cmd, err := a.j.recordRegistryDeadline(t.Context(), a.s.Tip, a.purge(), lab); err == nil || cmd != (registryExpiryPreview{}) || lab.removed != 0 {
				t.Fatal("unsafe purge")
			}
		})
	}
}

// Two authorized safety notifications may arrive together. They arbitrate
// against the same slot and expiry claim, even across separate DB handles.
func TestFirstUseExpiryRace(t *testing.T) {
	lab := expirySetup(t)
	a := lab.a
	a.now = a.j.p.From + 600
	idem := a.purge()
	other := *a.j
	other.db = journal(t, a.x.path)
	type result struct {
		v   registryExpiryPreview
		err error
	}
	ch := make(chan result, 2)
	for _, j := range []*initialTrial{a.j, &other} {
		go func() {
			transport := &expiryLab{registryLab: &registryLab{a: a, exists: true}}
			p, e := j.recordRegistryDeadline(t.Context(), a.s.Tip, idem, transport)
			ch <- result{p, e}
		}()
	}
	got := 0
	for k := 0; k < 2; k++ {
		r := <-ch
		if r.err == nil {
			if r.v.Receipt != idem.digest() {
				t.Fatal("wrong claim")
			}
			got++
		} else if r.v != (registryExpiryPreview{}) {
			t.Fatal("leaked demand")
		}
	}
	if got != 1 {
		t.Fatal("reservation count", got)
	}
	s, err := a.j.replay(t.Context(), a.j.db, idem.digest())
	if err != nil || s.Pending != idem.digest() || s.Next != "drop-digest" {
		t.Fatal("lost reservation", err)
	}
	a.s = s
	a.now = a.j.p.From + 720
	a.resume()
	if _, e := a.j.recordRegistryDeadline(t.Context(), a.s.Tip, a.purge(), lab); e == nil {
		t.Fatal("unsafe second reservation")
	}
}
