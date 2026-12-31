//go:build linux

package supervisor

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
)

func pilotScope(p Profile, role string, epoch int64) Request {
	r := sample(p)
	r.Action, r.Policy = "open", domain.Key("policy")
	s := &Scope{Run: domain.Key("run"), Input: domain.Key(role), Role: role, Model: p.Model, Effort: p.Effort, Account: p.Account, Policy: r.Policy, Epoch: epoch}
	s.Workspace = domain.Key(s.Run, role, epoch)
	r.Scope = s
	return r
}

func TestOperatorGrantScope(t *testing.T) {
	p := example()
	o := Operator{profile: p}
	q := o.challenge(pilotScope(p, "spec", 2))
	now := q.Request.Issued
	pub, priv, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	sign := func(g Grant) []byte {
		body, _ := json.Marshal(g)
		sig := ed25519.Sign(priv, append([]byte("minka.operator.grant.v1\n"), body...))
		v, _ := json.Marshal(signedGrant{Body: body, Signature: sig})
		return v
	}
	g := Grant{ChallengeDigest: q.Digest(), Authorized: true, Expires: now + 130, LeaseUntil: now + 150, Run: q.Request.Scope.Run, Ticket: domain.Key("ticket"), WorkerIsolated: true, CheckerReady: true, ModelTransport: true, AccountAuthorized: true, IncludedOnly: true, BudgetApproved: true}
	raw := sign(g)
	if _, e = verifyGrant(raw, q, pub, now); e != nil {
		t.Fatal(e)
	}
	other, _, _ := ed25519.GenerateKey(rand.Reader)
	if _, e = verifyGrant(raw, q, other, now); e == nil {
		t.Fatal("untrusted signer")
	}
	for name, mutate := range map[string]func(*Challenge){
		"alias":        func(x *Challenge) { x.Request.Account = "other" },
		"image":        func(x *Challenge) { x.Request.WorkerDigest = domain.Key("other") },
		"lease":        func(x *Challenge) { x.Request = pilotScope(p, "spec", 3) },
		"installation": func(x *Challenge) { x.Installation = domain.Key("other") },
		"nonce":        func(x *Challenge) { x.Request.Nonce = rand.Text() },
	} {
		v := q
		mutate(&v)
		if _, e = verifyGrant(raw, v, pub, now); e == nil {
			t.Fatal("accepted changed " + name)
		}
	}
	for name, mutate := range map[string]func(*Grant){
		"expired":       func(x *Grant) { x.Expires = now },
		"unleased":      func(x *Grant) { x.LeaseUntil = now + 1 },
		"different run": func(x *Grant) { x.Run = domain.Key("different") },
		"model":         func(x *Grant) { x.ModelTransport = false },
		"budget":        func(x *Grant) { x.BudgetApproved = false },
		"included":      func(x *Grant) { x.IncludedOnly = false },
		"isolation":     func(x *Grant) { x.WorkerIsolated = false },
		"checker":       func(x *Grant) { x.CheckerReady = false },
	} {
		v := g
		mutate(&v)
		if _, e = verifyGrant(sign(v), q, pub, now); e == nil {
			t.Fatal("accepted " + name)
		}
	}
	q.Request.Action = "seal"
	g.ChallengeDigest = q.Digest()
	if _, e = verifyGrant(sign(g), q, pub, now); e == nil {
		t.Fatal("seal without revoked writes")
	}
	q.Request.Action, q.Request.Scope = "decide", nil
	q.Request.Decision = &Decision{Run: g.Run, Subject: domain.Key("subject"), Actor: "human", Delivery: "review", Allow: true}
	g.ChallengeDigest = q.Digest()
	g.ApprovalSubject, g.ReviewExpires = q.Request.Decision.Subject, now+300
	if _, e = verifyGrant(sign(g), q, pub, now); e == nil {
		t.Fatal("unauthorized reviewer")
	}
	g.ApproverRole = "spec-reviewer"
	if _, e = verifyGrant(sign(g), q, pub, now); e != nil {
		t.Fatal(e)
	}
	g.ApprovalSubject = domain.Key("other")
	if _, e = verifyGrant(sign(g), q, pub, now); e == nil {
		t.Fatal("wrong review subject")
	}
}

// Test the durable state machine directly, without starting a model, launcher,
// authority or checker. A reserved channel survives loss of process state.
func TestOperatorLedger(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	if e := os.Chmod(dir, 0700); e != nil {
		t.Fatal(e)
	}
	p := example()
	o := &Operator{profile: p, pending: map[string]time.Time{}}
	reopen := func() {
		if o.ledger != nil {
			if e := o.ledger.Close(); e != nil {
				t.Fatal(e)
			}
		}
		db, e := openLedger(ctx, dir)
		if e != nil {
			t.Fatal(e)
		}
		o.ledger = db
	}
	reopen()
	defer func() { o.ledger.Close() }()
	spec, dev := pilotScope(p, "spec", 2), pilotScope(p, "implement", 4)
	now := spec.Issued
	g := Grant{Run: spec.Scope.Run, Ticket: domain.Key("ticket"), Expires: now + 130, ApprovalSubject: domain.Key("subject"), ReviewExpires: now + 600}
	check := func(r Request, ok bool) {
		t.Helper()
		if !validAction(r) {
			t.Fatal("invalid test request")
		}
		if e := o.record(ctx, r, g, now); (e == nil) != ok {
			t.Fatalf("%s accepted=%v, wanted %v (%v)", r.Action, e == nil, ok, e)
		}
	}
	check(spec, false)
	admission := sample(p)
	admission.Action, admission.Ticket, admission.Policy = "admit", g.Ticket, spec.Policy
	check(admission, true)
	reopen()
	check(admission, false)
	admission.Nonce = rand.Text()
	check(admission, true)
	admission.Policy, admission.Nonce = domain.Key("other"), rand.Text()
	check(admission, false)
	check(spec, true)
	reopen()
	check(pilotScope(p, "spec", 3), false)
	seal := func(r Request) {
		t.Helper()
		r.Nonce, r.Action = rand.Text(), "seal"
		check(r, false)
		if e := o.stopped(r); e != nil {
			t.Fatal(e)
		}
		check(r, true)
		o.pending[domain.Key(r)] = time.Unix(g.Expires, 0)
		if o.Seal(ctx, r) != nil || o.Seal(ctx, r) == nil {
			t.Fatal("seal must consume one permission")
		}
	}
	seal(spec)
	check(pilotScope(p, "spec", 5), false)
	check(dev, false)
	d := sample(p)
	d.Action, d.Policy = "decide", spec.Policy
	d.Decision = &Decision{Run: g.Run, Subject: g.ApprovalSubject, Actor: "reviewer", Delivery: "review", Allow: true}
	check(d, true)
	d.Nonce = rand.Text()
	check(d, true)
	d.Nonce, d.Decision.Actor = rand.Text(), "other"
	check(d, false)
	g.ApprovalSubject = domain.Key("wrong")
	check(dev, false)
	g.ApprovalSubject = d.Decision.Subject
	check(dev, true)
	c := sample(p)
	c.Action, c.Policy = "check", dev.Policy
	c.Check = &Check{Run: g.Run, Policy: c.Policy, Input: domain.Key("build"), Node: "local_build", Head: strings.Repeat("a", 40), Source: domain.Key("main.go"), Epoch: 5}
	check(c, false)
	seal(dev)
	check(c, true)
	c.Nonce = rand.Text()
	check(c, false)
	c.Check.Node, c.Check.Epoch, c.Check.Input, c.Check.Tests = "qa_execute", 6, domain.Key("test"), domain.Key("tests")
	c.Check.Head = strings.Repeat("b", 40)
	check(c, false)
	c.Check.Head = strings.Repeat("a", 40)
	check(c, true)
}

func TestOperatorRejectsMutableLauncher(t *testing.T) {
	path := filepath.Join(t.TempDir(), "launcher")
	b := []byte("\x7fELF")
	if e := os.WriteFile(path, b, 0700); e != nil {
		t.Fatal(e)
	}
	if _, e := pinnedLauncher(Settings{Launcher: path, LauncherDigest: domain.Hash(b)}); e == nil {
		t.Fatal("mutable launcher accepted")
	}
	o := Operator{}
	if _, e := o.Start(t.Context(), pilotScope(example(), "spec", 2)); e == nil {
		t.Fatal("launch before permission")
	}
}
