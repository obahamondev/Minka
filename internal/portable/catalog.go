package portable

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/obahamondev/Minka/internal/agent"
	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/catalogcheck"
	"github.com/obahamondev/Minka/internal/catalogspec"
	"github.com/obahamondev/Minka/internal/catalogwork"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/release"
)

// CatalogRun is a second ticket. The original run is always opened through
// its own verifier. There is no route from an imported demonstration, a
// copied receipt, the offline template or an unapproved spec to a model turn.
type CatalogRun struct {
	Pilot         Run
	Worker        Worker
	State         string
	ControllerSHA string
}

type PilotGate struct {
	Request, Manifest, SHA string
	Run                    int64
	Attempt                int
}

type catalogRequest struct {
	Base, Ticket, Policy, Model, Tests string
	Pilot                              PilotGate
	Proof                              string
}

func (r catalogRequest) digest() string { return domain.Key("cat18.request.v1", r) }
func (r catalogRequest) valid() bool {
	p := r.Pilot
	return domain.SHA(r.Base) && domain.SHA(p.SHA) && r.Base != p.SHA && p.Run > 0 && p.Attempt > 0 &&
		domain.Digest(p.Manifest) && domain.Digest(p.Request) && domain.Digest(r.Proof) &&
		r.Ticket == catalogspec.TicketHash && domain.Hash(catalogspec.Ticket()) == r.Ticket &&
		r.Model == catalogwork.Model && r.Tests == catalogcheck.ContractDigest() && r.Policy == catalogwork.Policy()
}

type catalogState struct {
	state
	request catalogRequest
	prior   Checkpoint
}

func (g PilotGate) approved(cp Checkpoint) bool {
	return cp.Status == "waiting_for_independent_ci" && cp.Ticket == "PILOT-42" && cp.Revision == "v1" &&
		g.Manifest == cp.Manifest && g.Request == cp.Request && cp.Development != nil &&
		domain.Digest(cp.Decision) && cp.Spec.Tokens > 0 && cp.Development.Tokens > 0 &&
		cp.Spec.Thread != cp.Development.Thread && cp.Spec.Turn != cp.Development.Turn
}

// Only a trusted local PILOT-42 journal and a fresh, independent Actions
// lookup admit this request. Store the proof digest, never a credential.
func (x CatalogRun) Prepare(ctx context.Context, base string, g PilotGate) (string, Report, error) {
	var rep Report
	if x.Worker == nil || base != x.ControllerSHA || !domain.SHA(base) || !domain.SHA(g.SHA) || base == g.SHA || g.Run <= 0 || g.Attempt <= 0 ||
		!filepath.IsAbs(x.State) || x.State != filepath.Clean(x.State) || !domain.Digest(g.Manifest) {
		return "", rep, domain.ErrInvalid
	}
	if _, e := os.Lstat(x.State); !errors.Is(e, os.ErrNotExist) {
		return "", rep, domain.ErrConflict
	}
	p, e := x.Pilot.open(g.Request)
	if e != nil {
		return "", rep, e
	}
	defer p.Close()
	if _, e = p.Lstat("cat18.binding"); !errors.Is(e, os.ErrNotExist) {
		return "", rep, domain.ErrConflict
	}
	prior, e := p.inspect()
	if e != nil || !g.approved(prior) || p.req.Model != catalogwork.Model {
		return "", rep, domain.ErrWait
	}
	ev, e := x.Pilot.Receipt(ctx, g.Request, g.SHA, g.Run, g.Attempt)
	if e != nil {
		return "", rep, e
	}
	if ev.Status != "portable_checks_passed" || ev.Manifest != g.Manifest || ev.Decision != prior.Decision || ev.SHA != g.SHA || ev.Request != g.Request {
		return "", rep, domain.ErrStale
	}
	r := catalogRequest{Base: base, Ticket: catalogspec.TicketHash, Policy: catalogwork.Policy(), Model: catalogwork.Model, Tests: catalogcheck.ContractDigest(), Pilot: g, Proof: ev.Proof}
	if !r.valid() {
		return "", rep, domain.ErrDenied
	}
	ctx, stop := context.WithTimeout(ctx, 90*time.Second)
	defer stop()
	_, rep, e = call(ctx, x.Worker, p.req.CLI, agent.ScopedCall{Salt: p.req.Salt, Probe: true, Request: agent.Request{Scope: agent.Scope{Model: r.Model, Effort: "low"}}})
	if e != nil {
		return "", rep, e
	}
	if !rep.Signed || rep.App.AccountBinding != p.req.Account || rep.App.Salt != p.req.Salt {
		return "", rep, domain.ErrDenied
	}
	root, e := openState(x.State, true)
	if e != nil {
		return "", rep, e
	}
	defer root.Close()
	s := state{Root: root}
	if e = s.save("request.json", r); e != nil {
		return "", rep, e
	}
	binding, e := bindCatalog(x.State, r.digest())
	if e != nil {
		return "", rep, e
	}
	// A second state cannot spend the same pilot's admission twice.
	if e = p.save("cat18.binding", binding); e != nil {
		return "", rep, e
	}
	return r.digest(), rep, nil
}
func bindCatalog(dir, pin string) (string, error) {
	real, e := filepath.EvalSymlinks(dir)
	if e != nil {
		return "", domain.ErrDenied
	}
	return domain.Key("cat18.binding.v1", real, pin), nil
}

func (x CatalogRun) open(pin string) (catalogState, error) {
	var zero catalogState
	if !domain.Digest(pin) {
		return zero, domain.ErrInvalid
	}
	root, e := openState(x.State, false)
	if e != nil {
		return zero, e
	}
	ok := false
	defer func() {
		if !ok {
			root.Close()
		}
	}()
	s := catalogState{state: state{Root: root}}
	if s.load("request.json", &s.request) != nil || s.request.digest() != pin || s.request.Base != x.ControllerSHA || !s.request.valid() {
		return zero, domain.ErrStale
	}
	if err := s.journalOrder(); err != nil {
		return zero, err
	}
	g := s.request.Pilot
	p, e := x.Pilot.open(g.Request)
	if e != nil {
		return zero, e
	}
	defer p.Close()
	binding, e := bindCatalog(x.State, pin)
	var marker string
	if e != nil || p.load("cat18.binding", &marker) != nil || marker != binding || p.req.Model != catalogwork.Model {
		return zero, domain.ErrStale
	}
	s.prior, e = p.inspect()
	if e != nil || !g.approved(s.prior) {
		return zero, domain.ErrStale
	}
	// Re-validate the previously fetched observation against the local
	// journal on every operation. No model can create or update this file.
	var ev Evidence
	if p.load(fmt.Sprintf("portable-%d-%d.json", g.Run, g.Attempt), &ev) != nil || ev.Proof != s.request.Proof ||
		ev.SHA != g.SHA || ev.Run != g.Run || ev.Attempt != g.Attempt || ev.Status != "portable_checks_passed" ||
		ev.Passed != 3 || ev.BuildJob <= 0 || ev.QAJob <= 0 || ev.BuildJob == ev.QAJob || ev.Workflow != workflow || ev.Completed.IsZero() {
		return zero, domain.ErrCorrupt
	}
	ev.Proof = ""
	cp := s.prior
	cp.Status = "portable_checks_passed"
	if domain.Key("portable-evidence.v1", ev, trustedInputs) != s.request.Proof || domain.Key(cp) != domain.Key(ev.Checkpoint) {
		return zero, domain.ErrCorrupt
	}
	s.req = p.req // only the immutable CLI, salt and account are used by measuredTurn
	ok = true
	return s, nil
}

func (s catalogState) renderReview(answer []byte) (artifacts.Bundle, error) {
	return catalogspec.Compile(s.request.Base, s.request.digest(), catalogwork.Paths(), answer)
}

// All directory segments are controlled by the task contract. Reject symlinks,
// leaked mode bits and extra files before reporting a candidate ready to review.
func (s catalogState) files(prefix string, b artifacts.Bundle, project bool) error {
	if prefix != "review" && prefix != "candidate" || len(b) != 11 {
		return domain.ErrInvalid
	}
	expected := map[string]bool{}
	for file, data := range b {
		if strings.ContainsAny(file, "\\\x00") || file == "." || !filepath.IsLocal(file) || filepath.Clean(file) != file || len(data) == 0 || len(data) > 256<<10 {
			return domain.ErrInvalid
		}
		name := prefix + "/" + file
		expected[name] = true
		for dir := filepath.Dir(name); dir != "."; dir = filepath.Dir(dir) {
			expected[dir] = true
		}
		if project {
			for _, dir := range ancestors(name) {
				if e := s.Mkdir(dir, 0700); e != nil && !errors.Is(e, os.ErrExist) {
					return domain.ErrCorrupt
				}
				info, e := s.Lstat(dir)
				if e != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
					return domain.ErrCorrupt
				}
			}
			if _, e := s.Lstat(name); errors.Is(e, os.ErrNotExist) {
				if e = s.write(name, data); e != nil {
					return e
				}
			}
		}
	}
	// Read only reviewed names and compare each file with its exact
	// reconstructed bytes. Infrastructure is embedded source, not a model
	// response. Untrusted fields were separately scanned before assembly.
	return s.checkTree(prefix, prefix, b, expected)
}
func ancestors(path string) []string {
	var dirs []string
	for d := filepath.Dir(path); d != "."; d = filepath.Dir(d) {
		dirs = append([]string{d}, dirs...)
	}
	return dirs
}
func (s catalogState) checkTree(root, dir string, b artifacts.Bundle, expected map[string]bool) error {
	info, e := s.Lstat(dir)
	if e != nil || !info.IsDir() || info.Mode().Perm() != 0700 || !expected[dir] {
		return domain.ErrCorrupt
	}
	delete(expected, dir)
	d, e := s.Open(dir)
	if e != nil {
		return domain.ErrCorrupt
	}
	files, e := d.ReadDir(len(expected) + 1)
	d.Close()
	if e != nil || len(files) == 0 || len(files) > len(expected) {
		return domain.ErrCorrupt
	}
	for _, f := range files {
		path := dir + "/" + f.Name()
		if !expected[path] {
			return domain.ErrCorrupt
		}
		if f.IsDir() {
			if e = s.checkTree(root, path, b, expected); e != nil {
				return e
			}
			continue
		}
		want := b[strings.TrimPrefix(path, root+"/")]
		info, e := s.Lstat(path)
		if e != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() != int64(len(want)) || len(want) == 0 {
			return domain.ErrCorrupt
		}
		got, e := s.ReadFile(path)
		if e != nil || !bytes.Equal(got, want) {
			return domain.ErrCorrupt
		}
		delete(expected, path)
	}
	if dir == root && len(expected) != 0 {
		return domain.ErrCorrupt
	}
	return nil
}

func (s catalogState) distinct(t Turn) bool {
	if s.prior.Development == nil {
		return false
	}
	for _, old := range []Turn{s.prior.Spec, *s.prior.Development} {
		if old.Thread == t.Thread || old.Turn == t.Turn {
			return false
		}
	}
	return true
}
func (s catalogState) reviewCatalog() (record, string, error) {
	rec, e := s.checkRecord("spec", s.request.digest())
	if e != nil {
		return record{}, "", e
	}
	if !s.distinct(rec.Proof) {
		return record{}, "", domain.ErrCorrupt
	}
	b, e := s.renderReview(rec.Answer)
	if e != nil {
		return record{}, "", e
	}
	if e = s.files("review", b, false); e != nil {
		return record{}, "", e
	}
	return rec, manifest(b), nil
}
func (s catalogState) approvalPin(rec record, m string) string {
	return domain.Key("cat18.approve.v1", s.request.digest(), rec.Proof, m)
}
func (s catalogState) approved(rec record, m string) (decision, error) {
	var d decision
	if s.load("approval.json", &d) != nil || !domain.Digest(d.ID) || d.Subject != s.approvalPin(rec, m) || d.Manifest != m ||
		d.Recorded.Before(rec.Proof.Completed) || d.Recorded.After(time.Now().UTC()) || !d.Expires.Equal(expiry(rec, d.Recorded)) || !d.Expires.After(d.Recorded) {
		return decision{}, domain.ErrStale
	}
	return d, nil
}
func (x CatalogRun) Approve(pin, subject, m, id string) (time.Time, error) {
	var zero time.Time
	s, e := x.open(pin)
	if e != nil {
		return zero, e
	}
	defer s.Close()
	rec, want, e := s.reviewCatalog()
	if e != nil {
		return zero, e
	}
	if m != want || subject != s.approvalPin(rec, m) || !domain.ID(id) || domain.Sensitive([]byte(id)) {
		return zero, domain.ErrDenied
	}
	now := time.Now().UTC()
	d := decision{Subject: subject, Manifest: m, ID: domain.Key("cat18.decision.v1", pin, id), Recorded: now, Expires: expiry(rec, now)}
	if !d.Expires.After(now) {
		return zero, domain.ErrStale
	}
	if e = s.save("approval.json", d); e != nil {
		return zero, e
	}
	return d.Expires, nil
}

func (s catalogState) sealed() error {
	var r catalogRequest
	if s.load("request.json", &r) != nil || r != s.request {
		return domain.ErrStale
	}
	return nil
}

func (s catalogState) generateCatalog(ctx context.Context, w Worker, previous *record, d decision) (record, Report, error) {
	now := time.Now().UTC()
	pin := s.request.digest()
	role, input, remaining := "spec", pin, MaxTokens
	deadline := now.Add(30 * time.Minute)
	prompt, schema := catalogspec.Prompt, catalogspec.Schema()
	validate := func(raw []byte) error { _, e := s.renderReview(raw); return e }
	if previous != nil {
		role, input = "implement", domain.Key("cat18.dev.v1", pin, d)
		remaining -= previous.Proof.Tokens
		deadline = d.Expires
		prompt, schema = catalogwork.Task+string(previous.Answer), catalogwork.Schema()
		validate = func(raw []byte) error { _, e := catalogwork.Assemble(raw); return e }
	}
	if remaining < 1 {
		return record{}, Report{}, domain.ErrBudget
	}
	if !deadline.After(now) {
		return record{}, Report{}, domain.ErrStale
	}
	req := agent.Request{
		Scope:     agent.Scope{Role: role, Run: pin, Workspace: "portable", Epoch: 1, Model: s.request.Model, Effort: "low", Policy: s.request.Policy, Input: input, Account: "operator"},
		MaxTokens: &remaining, Deadline: deadline, Prompt: prompt, Schema: schema, Validate: validate,
		Checkpoint: func(session agent.Session) error {
			thread := domain.Key("thread", session.Thread)
			if s.sealed() != nil || thread == s.prior.Spec.Thread || thread == s.prior.Development.Thread {
				return domain.ErrStale
			}
			if previous != nil {
				fresh, m, e := s.reviewCatalog()
				if e != nil || fresh.Proof != previous.Proof || thread == fresh.Proof.Thread {
					return domain.ErrStale
				}
				current, e := s.approved(fresh, m)
				if e != nil || current != d {
					return domain.ErrStale
				}
			}
			if !time.Now().Before(deadline) {
				return domain.ErrStale
			}
			return s.save(role+".started", struct {
				Input   string
				Started time.Time
			}{input, now})
		},
	}
	return s.measuredTurn(ctx, w, req, now, previous)
}

// The checkpoint deliberately contains neither the App Server's private
// binding nor source text. A deployment requires a separate operator decision.
type CatalogCheckpoint struct {
	Checkpoint
	PilotProof, Policy, Tests string
	ReleaseInventory          string                 `json:",omitempty"`
	Files                     map[string]string      `json:",omitempty"`
	CI                        *catalogcheck.Evidence `json:",omitempty"`
}

func (s catalogState) inspectCatalog() (CatalogCheckpoint, error) {
	var empty CatalogCheckpoint
	spec, m, e := s.reviewCatalog()
	if e != nil {
		return empty, e
	}
	cp := CatalogCheckpoint{
		Checkpoint: Checkpoint{Basis: Basis, Ticket: "CAT-18", Revision: "v1", Base: s.request.Base, Request: s.request.digest(), Subject: s.approvalPin(spec, m), Manifest: m, Status: "waiting_for_review", Spec: spec.Proof, Tokens: spec.Proof.Tokens},
		PilotProof: s.request.Proof, Policy: s.request.Policy, Tests: s.request.Tests,
	}
	if _, e = s.Lstat("approval.json"); errors.Is(e, os.ErrNotExist) {
		if _, e = s.Lstat("implement.started"); !errors.Is(e, os.ErrNotExist) {
			return empty, domain.ErrCorrupt
		}
		return cp, nil
	}
	d, e := s.approved(spec, m)
	if e != nil {
		return empty, e
	}
	cp.Decision = d.ID
	cp.Status = "approved"
	if _, e = s.Lstat("implement.started"); errors.Is(e, os.ErrNotExist) {
		if !time.Now().Before(d.Expires) {
			cp.Status = "approval_expired"
		}
		return cp, nil
	}
	dev, e := s.checkRecord("implement", domain.Key("cat18.dev.v1", cp.Request, d))
	if e != nil {
		return empty, e
	}
	if !s.distinct(dev.Proof) || spec.Proof.Thread == dev.Proof.Thread || spec.Proof.Turn == dev.Proof.Turn ||
		dev.Proof.Started.Before(d.Recorded) || !dev.Proof.Completed.Before(d.Expires) || dev.Proof.Tokens > MaxTokens-cp.Tokens {
		return empty, domain.ErrCorrupt
	}
	b, e := catalogwork.Assemble(dev.Answer)
	if e != nil {
		return empty, e
	}
	if e = s.files("candidate", b, false); e != nil {
		return empty, e
	}
	cp.Development = &dev.Proof
	cp.Tokens += dev.Proof.Tokens
	cp.Files = catalogwork.Digests(b)
	cp.Candidate = domain.Key("cat18.candidate.v1", cp.Manifest, cp.Files)
	cp.Status = "waiting_for_independent_ci"
	return cp, nil
}

func (x CatalogRun) Inspect(pin string) (CatalogCheckpoint, error) {
	s, e := x.open(pin)
	if e != nil {
		return CatalogCheckpoint{}, e
	}
	defer s.Close()
	return s.inspectCatalog()
}

func (x CatalogRun) Step(ctx context.Context, pin, role string) (CatalogCheckpoint, Report, error) {
	var cp CatalogCheckpoint
	var rep Report
	s, e := x.open(pin)
	if e != nil {
		return cp, rep, e
	}
	defer s.Close()
	input := pin
	var previous *record
	var d decision
	switch role {
	case "spec":
	case "implement":
		spec, m, e := s.reviewCatalog()
		if e != nil {
			return cp, rep, e
		}
		d, e = s.approved(spec, m)
		if e != nil {
			return cp, rep, e
		}
		previous = &spec
		input = domain.Key("cat18.dev.v1", pin, d)
	default:
		return cp, rep, domain.ErrInvalid
	}
	var rec record
	if _, e = s.Lstat(role + ".started"); errors.Is(e, os.ErrNotExist) {
		if _, e = s.Lstat(role + ".json"); !errors.Is(e, os.ErrNotExist) {
			return cp, rep, domain.ErrCorrupt
		}
		rec, rep, e = s.generateCatalog(ctx, x.Worker, previous, d)
	} else {
		rec, e = s.checkRecord(role, input)
		rep = Report{Basis: Basis, Stage: "recovered-without-turn"}
	}
	if e != nil {
		return cp, rep, e
	}
	if !s.distinct(rec.Proof) {
		return cp, rep, domain.ErrCorrupt
	}
	var b artifacts.Bundle
	prefix := "review"
	if role == "spec" {
		b, e = s.renderReview(rec.Answer)
	} else {
		if rec.Proof.Thread == previous.Proof.Thread || rec.Proof.Turn == previous.Proof.Turn || rec.Proof.Started.Before(d.Recorded) || !rec.Proof.Completed.Before(d.Expires) || rec.Proof.Tokens > MaxTokens-previous.Proof.Tokens {
			return cp, rep, domain.ErrCorrupt
		}
		prefix = "candidate"
		b, e = catalogwork.Assemble(rec.Answer)
	}
	if e != nil {
		return cp, rep, e
	}
	if e = s.files(prefix, b, true); e != nil {
		return cp, rep, e
	}
	cp, e = s.inspectCatalog()
	return cp, rep, e
}

// Receipt reads only the public candidate and Actions evidence. It cannot
// apply a migration, promote a release or deploy a project.
func (x CatalogRun) Receipt(ctx context.Context, pin, sha string, id int64, attempt int) (CatalogCheckpoint, error) {
	var empty CatalogCheckpoint
	s, e := x.open(pin)
	if e != nil {
		return empty, e
	}
	defer s.Close()
	cp, e := s.inspectCatalog()
	if e != nil || cp.Status != "waiting_for_independent_ci" {
		return empty, domain.ErrWait
	}
	ev, e := catalogcheck.Verify(ctx, cp.Base, sha, id, attempt, cp.Files)
	if e != nil {
		return empty, e
	}
	if !ev.Matches(cp.Base, cp.Files) || ev.Completed.Before(cp.Development.Completed.Add(-2*time.Minute)) {
		return empty, domain.ErrStale
	}
	cp.Status = CatalogPending
	cp.CI = &ev
	inventory, e := release.ReviewCatalogSource(cp.Base, cp.Manifest, cp.Decision, cp.Candidate, cp.Files, ev)
	if e != nil || domain.Sensitive(inventory) {
		return empty, domain.ErrCorrupt
	}
	cp.ReleaseInventory = domain.Hash(inventory)
	if e = s.project(fmt.Sprintf("review-%d-%d.json", id, attempt), inventory); e != nil {
		return empty, e
	}
	raw, e := json.MarshalIndent(cp, "", "  ")
	if e != nil || domain.Sensitive(raw) {
		return empty, domain.ErrCorrupt
	}
	if e = s.project(fmt.Sprintf("catalog-%d-%d.json", id, attempt), append(raw, '\n')); e != nil {
		return empty, e
	}
	return cp, nil
}
