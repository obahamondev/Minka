package portable

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"time"

	"github.com/obahamondev/Minka/internal/agent"
	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/design"
	"github.com/obahamondev/Minka/internal/domain"
)

// A transfer contains only the approved synthetic SPEC narrative, hashed
// observations and dates. No candidate source, identity, credential, prompt,
// untrusted markup, filesystem path or externally supplied CI result.
const transferVersion = "minka.portable.transfer.v1"
const MaxTransferBytes = 32 << 10
const Repository = repo

type packet struct {
	Version, Destination, Policy string
	Journal                      Journal
	Narrative                    Narrative
}

type Journal struct {
	Checkpoint
	Model             string
	Approved, Expires time.Time
}

type Actions struct {
	SHA     string
	Run     int64
	Attempt int
}

// Archive is a projection for authenticated, read-only views. Its journal
// remains an observation under operator custody, including after CI passes.
type Archive struct {
	Journal
	CI *Checks
}
type Checks struct {
	Actions
	BuildJob, QAJob int64
	Completed       time.Time
	Proof           string
}

func (a Archive) StatusCode() string {
	if a.CI != nil {
		return "portable_checks_passed"
	}
	return a.Status
}

var modelName = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9._-]{0,99}$")
var localText = regexp.MustCompile(`(?i)(@|\\|~/|/(users|home|private|var|tmp|opt|workspace|mnt|volumes|root|etc)/|[.]codex|auth[.]json|begin [a-z ]*private key)`)

// Check decoded strings. JSON escaping alone (for example an ampersand)
// must neither trigger an exclusion nor hide a path or address.
func publicNarrative(n Narrative) bool {
	for _, v := range []string{n.Summary, n.Actor, n.Input, n.Output, n.Capability, n.Purpose, n.Decision, n.Alternative, n.Security, n.Availability, n.Exclusion, n.Rollout, n.Rollback} {
		if localText.MatchString(v) || domain.Sensitive([]byte(v)) {
			return false
		}
	}
	return true
}

func (j Journal) valid() bool {
	spec, dev := j.Spec, j.Development
	if j.Basis != Basis || j.Ticket != "PILOT-42" || j.Revision != "v1" || !domain.SHA(j.Base) || !domain.Digest(j.Request) ||
		!domain.Digest(j.Decision) || !domain.Digest(j.Manifest) || !domain.Digest(j.Candidate) || !modelName.MatchString(j.Model) || domain.Sensitive([]byte(j.Model)) ||
		j.Status != "waiting_for_independent_ci" || dev == nil || j.CostUSD != nil ||
		j.Subject != domain.Key("portable.approve.v1", j.Request, spec, j.Manifest) ||
		spec.Role != "spec" || dev.Role != "implement" || spec.Input != j.Request || spec.Thread == dev.Thread || spec.Turn == dev.Turn {
		return false
	}
	for _, v := range []Turn{spec, *dev} {
		if !domain.Digest(v.Thread) || !domain.Digest(v.Turn) || !domain.Digest(v.Server) || !domain.Digest(v.Output) ||
			v.Tokens < 1 || v.Tokens > MaxTokens || v.Started.Unix() <= 0 || v.Completed.Before(v.Started) || v.Completed.After(time.Now().UTC()) {
			return false
		}
	}
	d := decision{Subject: j.Subject, Manifest: j.Manifest, ID: j.Decision, Recorded: j.Approved, Expires: j.Expires}
	return j.Tokens == spec.Tokens+dev.Tokens && j.Tokens <= MaxTokens &&
		!j.Approved.Before(spec.Completed) && j.Expires.Equal(expiry(record{Proof: spec}, j.Approved)) &&
		dev.Input == domain.Key(j.Request, d) && !dev.Started.Before(j.Approved) && dev.Completed.Before(j.Expires)
}

// Valid checks persisted consistency. Only CheckActions can import a CI result.
func (a Archive) Valid() bool {
	if !a.Journal.valid() {
		return false
	}
	c := a.CI
	if c == nil {
		return true
	}
	if !domain.SHA(c.SHA) || c.SHA == a.Base || c.Run < 1 || c.Attempt < 1 || c.BuildJob < 1 || c.QAJob < 1 || c.BuildJob == c.QAJob ||
		c.Completed.Before(a.Development.Completed.Add(-2*time.Minute)) {
		return false
	}
	e := Evidence{Checkpoint: a.Checkpoint, SHA: c.SHA, Workflow: workflow, Run: c.Run, Attempt: c.Attempt, BuildJob: c.BuildJob, QAJob: c.QAJob,
		URL: fmt.Sprintf("https://github.com/%s/actions/runs/%d/attempts/%d", repo, c.Run, c.Attempt), Passed: 3, Completed: c.Completed}
	e.Status = "portable_checks_passed"
	return c.Proof == domain.Key("portable-evidence.v1", e, trustedInputs)
}

func (a Archive) Review(b artifacts.Bundle) (design.Manifest, error) {
	if !a.Valid() {
		return design.Manifest{}, domain.ErrCorrupt
	}
	scope := design.Scope{Workspace: "portable", Project: "pilot", Ticket: a.Ticket, Revision: a.Revision, Input: TicketHash, Policy: a.Request}
	m, e := design.Verify(b, scope, a.Manifest)
	if e != nil || len(b) != len(m.Files)+1 {
		return design.Manifest{}, domain.ErrCorrupt
	}
	return m, nil
}

// Export first checks both completed claims, the exact operator decision,
// every reviewed byte and the original formatted candidate under the pin.
// It cannot open a model channel or create/repair a claim.
func (x Run) Export(pin, manifestPin, destination string) ([]byte, error) {
	dir, e := filepath.EvalSymlinks(x.State)
	if e != nil || dir != x.State || !domain.Digest(manifestPin) || !domain.Digest(destination) {
		return nil, domain.ErrDenied
	}
	s, e := x.open(pin)
	if e != nil {
		return nil, e
	}
	defer s.Close()
	cp, e := s.inspect()
	if e != nil {
		return nil, e
	}
	if cp.Status != "waiting_for_independent_ci" || cp.Manifest != manifestPin || cp.Development == nil {
		return nil, domain.ErrWait
	}
	spec, e := s.checkRecord("spec", pin)
	if e != nil || spec.Proof != cp.Spec {
		return nil, domain.ErrCorrupt
	}
	d, e := s.approval(spec, cp.Manifest)
	if e != nil || d.ID != cp.Decision {
		return nil, domain.ErrStale
	}
	v := packet{Version: transferVersion, Destination: destination, Policy: policyDigest(), Journal: Journal{cp, s.req.Model, d.Recorded, d.Expires}}
	if domain.Strict(spec.Answer, &v.Narrative) != nil {
		return nil, domain.ErrCorrupt
	}
	b, e := json.Marshal(v)
	if e != nil || len(b) > MaxTransferBytes || domain.Sensitive(b) || !publicNarrative(v.Narrative) || !v.Journal.valid() {
		return nil, domain.ErrDenied
	}
	// The transfer is canonical. Changing a field's spelling cannot change
	// the answer digest on the receiving machine.
	public, _ := json.Marshal(v.Narrative)
	if agent.AnswerDigest(public) != cp.Spec.Output {
		return nil, domain.ErrCorrupt
	}
	return b, nil
}

// Receive requires a digest supplied by the trusted export operator over
// an independent channel. Never derive that pin from a received document.
func Receive(ticket, data []byte, expected, pin, manifestPin, destination string) (Archive, artifacts.Bundle, error) {
	var v packet
	c, e := loadContract(ticket)
	if e != nil || len(data) > MaxTransferBytes || domain.Hash(data) != expected || domain.Sensitive(data) ||
		domain.Strict(data, &v) != nil || v.Version != transferVersion || !domain.Digest(destination) || v.Destination != destination ||
		v.Policy != policyDigest() || !v.Journal.valid() || v.Journal.Request != pin || v.Journal.Manifest != manifestPin {
		return Archive{}, nil, domain.ErrDenied
	}
	canonical, _ := json.Marshal(v)
	raw, _ := json.Marshal(v.Narrative)
	if domain.Hash(canonical) != expected || !publicNarrative(v.Narrative) || agent.AnswerDigest(raw) != v.Journal.Spec.Output {
		return Archive{}, nil, domain.ErrCorrupt
	}
	b, e := c.renderPinned(v.Journal.Base, pin, raw)
	if e != nil || manifest(b) != manifestPin {
		return Archive{}, nil, domain.ErrCorrupt
	}
	return Archive{Journal: v.Journal}, b, nil
}

// CheckActions never consumes a stored proof. Only the original verifier
// can supply successful checks, with the immutable tests for this ticket.
func (a Archive) CheckActions(ctx context.Context, ticket []byte, run Actions) (Archive, error) {
	c, e := loadContract(ticket)
	if e != nil || !a.Valid() || a.CI != nil {
		return Archive{}, domain.ErrDenied
	}
	proof, e := verifyActions(ctx, a.Checkpoint, domain.Hash(c.tests), run.SHA, run.Run, run.Attempt)
	if e != nil {
		return Archive{}, e
	}
	a.CI = &Checks{run, proof.BuildJob, proof.QAJob, proof.Completed, proof.Proof}
	if !a.Valid() {
		return Archive{}, domain.ErrCorrupt
	}
	return a, nil
}
