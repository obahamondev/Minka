package awstarget

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/release"
)

// A private, offline journal. No provider client, network, executable template,
// secret or live action can be obtained from it. ECR_ONLY has no ECS step.
// INITIAL_DEPLOY never goes through a healthy-predecessor update/rollback.
const (
	firstECR        = "ECR_ONLY"
	firstECS        = "INITIAL_DEPLOY"
	initialRegion   = "us-east-1"
	initialRegistry = trialAccount + ".dkr.ecr.us-east-1.amazonaws.com/minka-test-service"
)

type initialKeys struct {
	oidc                                                           InitialIdentity
	review, attestor, observer, safety, retirement, registryExpiry ed25519.PublicKey
}

func (k initialKeys) pin() string {
	if k.oidc.Pin() == "" {
		return ""
	}
	keys := []ed25519.PublicKey{k.review, k.attestor, k.observer, k.safety, k.retirement, k.registryExpiry}
	for i, pk := range keys {
		if len(pk) != ed25519.PublicKeySize || bytes.Equal(pk, make([]byte, ed25519.PublicKeySize)) {
			return ""
		}
		for _, v := range keys[:i] {
			if bytes.Equal(pk, v) {
				return ""
			}
		}
	}
	return domain.Key("minka.first.pins.v2", k.oidc.Pin(), keys)
}

type initialPlan struct {
	Publisher, Session, Mode, Controller, Template, Absent, EffectiveIAM, Cleanup, Guard, Hold, Quote, Account, Region string
	Reviewer, Ticket, Design, Pins, Admission, Scan, SBOM, Check                                                       string
	Run, Revision, Fence, From, Until, StopBy, RemoveBy, Estimate, Cap                                                 int64
	Publication                                                                                                        PublicationReceipt
	Service                                                                                                            ServiceFacts
	Workload                                                                                                           string
}

func (p initialPlan) subject() string { return domain.Key("minka.first.offline.v2", p) }

type initialTrial struct {
	p    initialPlan
	keys initialKeys
	db   *sql.DB
	// Installed independently of the submitter. The synthetic harness supplies
	// the clock and a live fence. A nil or failed check never starts work.
	now  func() int64
	live func(context.Context, initialPlan) error
}

// Reuse the release checks for the exact SERVICE, rather than minting an
// upload ticket from an image digest. This function cannot touch AWS. The
// existing publisher still owns its own validation and one-use ledger.
func prepareInitial(mode string, s ServicePublication, raw, sbom []byte, workload *release.Binding, k initialKeys) (initialPlan, error) {
	var z initialPlan
	if (mode != firstECR && mode != firstECS) || (mode == firstECS) != (workload != nil) || k.pin() == "" {
		return z, domain.ErrDenied
	}
	r, b, g, err := s.prepare(raw, sbom)
	if err != nil {
		return z, err
	}
	a, w, c := s.Grant.Review, s.Grant.Identity, s.Custodian
	if r.Account != trialAccount || c.Account != trialAccount || r.URI != initialRegistry || c.Controller != w.Controller ||
		c.Reviewer != a.ApprovedBy || !bytes.Equal(c.ReviewerKey, k.review) || !bytes.Equal(c.AttestorKey, k.attestor) ||
		!ed25519.Verify(k.review, []byte(s.Grant.subject(publishBundle)), s.Grant.HumanSignature) ||
		!ed25519.Verify(k.attestor, []byte(s.Grant.attestation(publishBundle)), s.Grant.AttestorSignature) ||
		s.Grant.checkScope(publishBundle, g.intent, nil, domain.Key(b.facts)) != nil ||
		a.ApprovedAt+600 < a.Expires || a.StopBy != a.ApprovedAt+900 || a.QuoteExpires < a.ApprovedAt+3600 || *a.LimitMicros > 250000 ||
		*a.CostMicros < 1 || *a.LimitMicros < *a.CostMicros || b.facts.Bytes > 8<<20 || b.facts.Bytes < 1 ||
		b.facts.Manifest == LabManifest || b.facts.Archive == LabArchive || b.facts.Candidate == w.Controller {
		return z, domain.ErrDenied
	}
	var dest string
	if workload != nil {
		d, p := workload.Destination, workload.Plan.Profile
		if !workload.Valid() || d.Account != trialAccount || d.Region != initialRegion || d.Slot != "minka-test" ||
			d.Resource != ecsPrefix(d)+"service/minka-test/minka-test-service" || d.Container != "service" ||
			workload.Revision != ecsPrefix(d)+"task-definition/minka-review-service:1" ||
			p.PermitRollback || p.Target != "ecs-fargate" || p.Project != "minka-test" || p.Environment != "staging" ||
			p.CostMicros == nil || p.CapMicros == nil || *p.CostMicros != *a.CostMicros || *p.CapMicros != *a.LimitMicros ||
			domain.Key(workload.Plan.Artifact) != domain.Key(r.Expected) {
			return z, domain.ErrDenied
		}
		dest = workload.Key()
	}
	pub := PublicationReceipt{Operation: r.Operation, Subject: s.Grant.subject(publishBundle), Archive: b.facts.Archive, Manifest: b.facts.Manifest, Source: r.FinalSHA, Registry: r.URI, Scope: s.Grant.releaseScope(), Smoke: s.Scan.Smoke, LowMedium: s.Scan.LowMedium}
	pub.Readback = domain.Key("minka.ecr.readback.v1", pub, r.Expected)
	return initialPlan{Publisher: w.Principal, Session: w.Session, Mode: mode, Controller: w.Controller, Template: a.Template, Absent: a.AccountDiff, EffectiveIAM: a.IAMEvidence, Cleanup: a.Cleanup, Guard: a.Watchdog, Hold: w.SpendHold, Quote: a.Quote, Account: r.Account, Region: initialRegion,
		Reviewer: a.ApprovedBy, Ticket: a.Ticket, Design: a.Design, Pins: k.pin(), Admission: a.Decision, Scan: a.Scan, SBOM: w.SBOM, Check: a.CheckDigest, Run: w.RunID, Revision: w.Revision, Fence: w.Fence, From: a.ApprovedAt, Until: a.Expires, StopBy: a.StopBy, RemoveBy: a.ApprovedAt + 3600, Estimate: *a.CostMicros, Cap: *a.LimitMicros, Publication: pub, Service: b.facts, Workload: dest}, nil
}

// There is only one regional TEST slot. An unresolved attempt owns it until
// independent absence, retirement and cost reconciliation. Never lease it
// to another controller merely because an approval or process expired.
func openInitial(ctx context.Context, db *sql.DB, p initialPlan, keys initialKeys, live func(context.Context, initialPlan) error) (*initialTrial, error) {
	if db == nil || live == nil || p.Account != trialAccount || p.Region != initialRegion || p.Pins == "" || p.Pins != keys.pin() ||
		p.Publication.Registry != initialRegistry || p.Service.Manifest == LabManifest || p.Service.Archive == LabArchive ||
		(p.Mode != firstECR && p.Mode != firstECS) || (p.Workload != "") != (p.Mode == firstECS) {
		return nil, domain.ErrDenied
	}
	_, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS minka_first_slot_v1 (
 slot INTEGER PRIMARY KEY CHECK(slot=1), owner TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS minka_first_event_v1 (
 plan TEXT NOT NULL, seq INTEGER NOT NULL, tip TEXT NOT NULL UNIQUE, claim TEXT NOT NULL UNIQUE,
 payload BLOB NOT NULL, PRIMARY KEY(plan,seq));
 CREATE TABLE IF NOT EXISTS minka_first_once_v1 (
 operation TEXT PRIMARY KEY, hold TEXT NOT NULL UNIQUE, plan TEXT NOT NULL UNIQUE)`)
	if err != nil {
		return nil, domain.ErrUnknown
	}
	return &initialTrial{p: p, keys: keys, db: db, now: func() int64 { return time.Now().Unix() }, live: live}, nil
}

type initialState struct {
	RegistryID, PublishReads string
	Settlement               string
	ChargedMicros            int64

	Seq                                                                                    int
	Tip, Next, Pending, Result                                                             string
	At                                                                                     int64
	Guard, Registry, Image, Network, Service, Started, Stopped, Verified, Failed, Incident bool
	Tasks, Topology                                                                        string
	Count                                                                                  int
}

type initialRequest struct {
	Plan, Previous, Action, Verb, Role, Claim string
	Session                                   firstSessionProof
	At                                        int64
	Evidence                                  firstEvidence
}

func (r initialRequest) subject() string { return domain.Key("minka.first.transition.v1", r) }

type initialEvent struct {
	Request        initialRequest
	Actor, Witness []byte
}

func (e initialEvent) digest() string { return domain.Key("minka.first.signed-event.v1", e) }

func firstRole(action, verb string) string {
	if verb == "abort" {
		return "stop"
	}
	if verb == "observe" {
		return "observe"
	}
	switch action {
	case "arm":
		return "guard"
	case "registry", "network", "zero":
		return "provision"
	case "publish":
		return "publish"
	case "start":
		return "initial"
	case "health", "cost":
		return "observe"
	case "stop":
		return "stop"
	case "drop-service", "drop-network", "drop-digest", "drop-registry":
		return "cleanup"
	case "retire":
		return "retire"
	}
	return ""
}
func forwardStep(action string) bool {
	switch action {
	case "arm", "registry", "publish", "network", "zero", "start", "health":
		return true
	}
	return false
}
func (s initialState) compensating() string {
	switch {
	case s.Started && !s.Stopped:
		return "stop"
	case s.Service:
		return "drop-service"
	case s.Network:
		return "drop-network"
	case s.Image:
		return "drop-digest"
	case s.Registry:
		return "drop-registry"
	case s.Guard:
		return "retire"
	default:
		return "cost"
	}
}
func (j *initialTrial) principal(r initialRequest) ed25519.PublicKey {
	switch {
	case r.Verb == "deadline-purge":
		return j.keys.registryExpiry
	case r.Verb == "abort" || r.Verb == "deadline-stop":
		return j.keys.safety
	case r.Verb == "observe":
		return j.keys.observer
	case r.Action == "retire":
		return j.keys.retirement
	case !forwardStep(r.Action):
		return j.keys.safety
	default:
		return j.keys.review
	}
}
func (j *initialTrial) request(s initialState, verb string, raw []byte, x firstEvidence, session firstSessionReadback) (initialRequest, error) {
	now := j.now()
	env := firstRole(s.Next, verb)
	id, e := j.keys.oidc.checkRun(raw, env, j.p.Controller, j.keys.oidc.Pin(), now, j.p.Run)
	if e != nil {
		return initialRequest{}, e
	}
	proof, err := j.p.sessionProof(session, env, id, now)
	if err != nil {
		return initialRequest{}, err
	}
	return initialRequest{Session: proof, Plan: j.p.subject(), Previous: s.Tip, Action: s.Next, Verb: verb, Claim: id, Role: "arn:aws:iam::" + trialAccount + ":role/minka-test-" + trialRole(env), At: now, Evidence: x}, nil
}

// No bearer token or long-lived key is stored. Each attestation is bound
// to the exact event, role, effective policy, availability and previous tip.
func (j *initialTrial) reduce(s initialState, e initialEvent) (initialState, error) {
	r, p := e.Request, j.p
	env := firstRole(r.Action, r.Verb)
	role := "arn:aws:iam::" + trialAccount + ":role/minka-test-" + trialRole(env)
	if r.Verb == "deadline-stop" {
		role = firstTimerRole
	} else if r.Verb == "deadline-purge" {
		role = registryExpiryRole
	}
	if r.Plan != p.subject() || s.Tip != r.Previous || s.Result != "" || r.Action != s.Next || r.At < s.At || r.At < p.From ||
		env == "" || r.Role != role || !domain.Digest(r.Claim) ||
		!ed25519.Verify(j.principal(r), []byte(r.subject()), e.Actor) ||
		!ed25519.Verify(j.keys.attestor, []byte(domain.Key("minka.first.attest.v1", r.subject(), e.Actor)), e.Witness) {
		return s, domain.ErrDenied
	}
	timed := r.Verb == "deadline-stop" || r.Verb == "deadline-purge"
	if (timed && r.Session != (firstSessionProof{})) || (!timed && !p.acceptSession(r.Session, env, r.Claim, r.At)) {
		return s, domain.ErrDenied
	}
	if r.Verb != "observe" && r.Verb != "deadline-purge" && r.Evidence != (firstEvidence{}) {
		return s, domain.ErrDenied
	}
	switch r.Verb {
	case "deadline-purge":
		if !p.mayPurge(s, r) {
			return s, domain.ErrDenied
		}
		s.Pending = e.digest()
		s.Failed = true
		s.Verified = false
	case "deadline-stop":
		if !p.mayDrain(s, r) {
			return s, domain.ErrDenied
		}
		s.Pending = e.digest()
		s.Next = "stop"
		s.Started = true
		s.Failed = true
		s.Verified = false
	case "abort":
		if !forwardStep(s.Next) || s.Seq == 0 {
			return s, domain.ErrDenied
		}
		// Never assume absence after a lost creation or publication response.
		// A pending scale request is special: the independently witnessed service
		// is already ours. Drain it even if its start acknowledgement was lost.
		if s.Pending != "" && s.Next != "start" && s.Next != "health" {
			return s, domain.ErrUnknown
		}
		if s.Pending != "" && s.Next == "start" {
			s.Started = true
		}
		s.Failed = true
		s.Pending = ""
		s.Next = s.compensating()
	case "reserve":
		if s.Pending != "" {
			return s, domain.ErrConflict
		}
		if forwardStep(r.Action) && (r.At >= p.Until || (r.Action == "start" && r.At+30 >= p.Until)) {
			return s, domain.ErrStale
		}
		s.Pending = e.digest()
	case "observe":
		if s.Pending == "" || s.Pending != r.Previous {
			return s, domain.ErrStale
		}
		if err := p.observe(&s, r); err != nil {
			return s, err
		}
		s.Pending = ""
	default:
		return s, domain.ErrDenied
	}
	if (p.Mode == firstECR && r.At > p.StopBy && (s.Image || r.Action == "drop-digest")) ||
		(r.At > p.StopBy && s.Started && !s.Stopped) || (r.Action == "stop" && r.At > p.StopBy) || (r.Action != "cost" && r.At > p.RemoveBy) {
		s.Incident = true
	}
	s.Seq++
	s.At = r.At
	s.Tip = e.digest()
	return s, nil
}

type initialRows interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func (j *initialTrial) replay(ctx context.Context, q initialRows, expected string) (initialState, error) {
	s := initialState{Next: "arm", Tip: j.p.subject()}
	if j.keys.pin() != j.p.Pins || j.p.Pins == "" || !domain.Digest(expected) {
		return s, domain.ErrDenied
	}
	rows, err := q.QueryContext(ctx, "SELECT seq,tip,claim,payload FROM minka_first_event_v1 WHERE plan=? ORDER BY seq LIMIT 41", s.Tip)
	if err != nil {
		return s, domain.ErrUnknown
	}
	defer rows.Close()
	for rows.Next() {
		var seq int
		var tip, claim string
		var b []byte
		var e initialEvent
		if rows.Scan(&seq, &tip, &claim, &b) != nil || seq != s.Seq+1 || seq > 40 || domain.Strict(b, &e) != nil || claim != e.Request.Claim || tip != e.digest() {
			return s, domain.ErrCorrupt
		}
		s, err = j.reduce(s, e)
		if err != nil {
			return s, domain.ErrCorrupt
		}
	}
	if rows.Err() != nil {
		return s, domain.ErrUnknown
	}
	if s.Tip != expected {
		return s, domain.ErrStale
	}
	return s, nil
}

// The independent caller must supply its own latest witnessed tip, including
// on restart. A lost reply requires readback, never a second reservation.
func (j *initialTrial) commit(ctx context.Context, expected string, raw []byte, e initialEvent) (initialState, error) {
	var z initialState
	r, p := e.Request, j.p
	if r.Verb == "deadline-stop" || r.Verb == "deadline-purge" {
		return z, domain.ErrDenied
	}
	if r.Plan != p.subject() || r.Previous != expected || j.now() < r.At || j.now()-r.At > 5 {
		return z, domain.ErrStale
	}
	env := firstRole(r.Action, r.Verb)
	id, err := j.keys.oidc.checkRun(raw, env, p.Controller, j.keys.oidc.Pin(), j.now(), p.Run)
	if err != nil || id != r.Claim {
		return z, domain.ErrDenied
	}
	tx, err := j.db.BeginTx(ctx, nil)
	if err != nil {
		return z, domain.ErrUnknown
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "INSERT OR IGNORE INTO minka_first_slot_v1(slot,owner) VALUES(1,?)", r.Plan); err != nil {
		return z, domain.ErrUnknown
	}
	var owner string
	if err = tx.QueryRowContext(ctx, "SELECT owner FROM minka_first_slot_v1 WHERE slot=1").Scan(&owner); err != nil || owner != r.Plan {
		return z, domain.ErrBusy
	}
	s, err := j.replay(ctx, tx, expected)
	if err != nil {
		return z, err
	}
	if s.Seq == 0 {
		if _, err = tx.ExecContext(ctx, "INSERT INTO minka_first_once_v1(operation,hold,plan) VALUES(?,?,?)", p.Publication.Operation, p.Hold, r.Plan); err != nil {
			return z, domain.ErrConflict
		}
	} else {
		var actual string
		if tx.QueryRowContext(ctx, "SELECT plan FROM minka_first_once_v1 WHERE operation=? AND hold=?", p.Publication.Operation, p.Hold).Scan(&actual) != nil || actual != r.Plan {
			return z, domain.ErrCorrupt
		}
	}
	n, err := j.reduce(s, e)
	if err != nil {
		return z, err
	}
	// The exact operation must be unused until this journal has reserved
	// publication. An absent response cannot overwrite a verified readback.
	if r.Verb == "reserve" && (r.Action == "arm" || r.Action == "publish") {
		var rows int
		if tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM minka_delivery_v1 WHERE operation=?", p.Publication.Operation).Scan(&rows) != nil || rows != 0 {
			return z, domain.ErrConflict
		}
	}
	if r.Verb == "observe" && r.Action == "publish" {
		var same, all int
		if tx.QueryRowContext(ctx, "SELECT COUNT(*), COUNT(CASE WHEN subject=? AND proof=? THEN 1 END) FROM minka_delivery_v1 WHERE operation=? AND step='registry-verified'", p.Publication.Subject, p.Publication.Readback, p.Publication.Operation).Scan(&all, &same) != nil {
			return z, domain.ErrUnknown
		}
		if n.Image && same != 1 {
			return z, domain.ErrWait
		}
		if !n.Image {
			if all != 0 {
				return z, domain.ErrConflict
			}
			var parts int
			if tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM minka_delivery_v1 WHERE operation=?", p.Publication.Operation).Scan(&parts) != nil || parts != 0 {
				// A possibly orphaned layer needs separate reconciliation. A missing
				// manifest alone is insufficient to prove no billable work.
				return z, domain.ErrUnknown
			}
		}
	}
	if r.Verb == "reserve" && forwardStep(r.Action) {
		if j.live == nil || j.live(ctx, p) != nil {
			return z, domain.ErrDenied
		}
		if j.now() >= p.Until || (r.Action == "start" && j.now()+30 >= p.Until) {
			return z, domain.ErrStale
		}
	}
	if j.now() < r.At || j.now()-r.At > 5 {
		return z, domain.ErrStale
	}
	if _, err := j.keys.oidc.checkRun(raw, env, p.Controller, j.keys.oidc.Pin(), j.now(), p.Run); err != nil || !p.acceptSession(r.Session, env, r.Claim, j.now()) {
		return z, domain.ErrStale
	}
	body, err := json.Marshal(e)
	if err != nil {
		return z, domain.ErrInvalid
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO minka_first_event_v1(plan,seq,tip,claim,payload) VALUES(?,?,?,?,?)", r.Plan, n.Seq, n.Tip, r.Claim, body); err != nil {
		return z, domain.ErrConflict
	}
	if n.Result != "" {
		if _, err = tx.ExecContext(ctx, "DELETE FROM minka_first_slot_v1 WHERE slot=1 AND owner=?", r.Plan); err != nil {
			return z, domain.ErrUnknown
		}
	}
	if err = tx.Commit(); err != nil {
		return z, domain.ErrUnknown
	}
	return n, nil
}

// publicationFence adds the first-use ledger to the existing gate. It
// cannot replace the publisher's own lease or mint a grant. Every SDK write
// rechecks both. A process restart must reload the independently witnessed
// pending head from this installation's journal.
func (j *initialTrial) publicationFence(tip string, upstream func(context.Context, LeaseCheck) error) func(context.Context, LeaseCheck) error {
	p := j.p
	bound := LeaseCheck{Operation: p.Publication.Operation, Subject: p.Publication.Subject, Decision: p.Admission,
		Ticket: p.Ticket, Design: p.Design, Actor: p.Reviewer, Role: "arn:aws:iam::" + trialAccount + ":role/minka-test-ecr-publisher",
		Account: p.Account, Region: p.Region, Session: p.Session, Watchdog: p.Guard, SpendHold: p.Hold, Revision: p.Revision,
		Fence: p.Fence, Expires: p.Until, StopBy: p.StopBy, Micros: p.Estimate}
	return func(ctx context.Context, q LeaseCheck) error {
		if q != bound || p.Account != trialAccount || p != j.p || j.live == nil || upstream == nil || j.now() >= p.Until ||
			upstream(ctx, q) != nil || j.live(ctx, p) != nil {
			return domain.ErrDenied
		}
		s, e := j.replay(ctx, j.db, tip)
		if e != nil || s.Next != "publish" || s.Pending != tip || !s.Guard || !s.Registry || s.Failed || s.Image ||
			j.now() < s.At || j.now() >= p.Until {
			return domain.ErrStale
		}
		var owner string
		if j.db.QueryRowContext(ctx, "SELECT owner FROM minka_first_slot_v1 WHERE slot=1").Scan(&owner) != nil || owner != p.subject() {
			return domain.ErrDenied
		}
		return ctx.Err()
	}
}
