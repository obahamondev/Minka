package portable

import (
	"bytes"
	"context"
	"errors"
	"os"
	"time"

	"github.com/obahamondev/Minka/internal/agent"
	"github.com/obahamondev/Minka/internal/domain"
)

type Checkpoint struct {
	Basis, Ticket, Revision, Base, Request, Subject, Manifest, Status string
	Spec                                                              Turn
	Decision                                                          string `json:",omitempty"`
	Development                                                       *Turn  `json:",omitempty"`
	Candidate                                                         string `json:",omitempty"`
	Tokens                                                            int64
	CostUSD                                                           *float64
}

func (s state) generate(ctx context.Context, w Worker, previous *record, d decision) (record, Report, error) {
	var empty record
	var rep Report
	if w == nil {
		return empty, rep, domain.ErrDenied
	}
	role, input, remaining := "spec", s.req.Digest(), MaxTokens
	now := time.Now().UTC()
	deadline := now.Add(30 * time.Minute)
	var spec []byte
	schema := specSchema
	validate := func(b []byte) error { _, e := s.render(s.req, b); return e }
	if previous != nil {
		role = "implement"
		input = domain.Key(s.req.Digest(), d)
		spec = previous.Answer
		schema = devSchema
		deadline = d.Expires
		remaining -= previous.Proof.Tokens
		validate = func(b []byte) error { _, e := candidate(b); return e }
	}
	if _, e := s.Lstat(role + ".started"); !errors.Is(e, os.ErrNotExist) {
		return empty, rep, domain.ErrConflict
	}
	if !deadline.After(now) {
		return empty, rep, domain.ErrStale
	}
	if remaining < 1 {
		return empty, rep, domain.ErrBudget
	}
	req := agent.Request{
		Scope:     agent.Scope{Role: role, Run: s.req.Digest(), Workspace: "portable", Epoch: 1, Model: s.req.Model, Effort: "low", Policy: s.req.Policy, Input: input, Account: "operator"},
		MaxTokens: &remaining, Deadline: deadline, Prompt: s.prompt(spec), Schema: schema, Validate: validate,
		Checkpoint: func(session agent.Session) error {
			if previous != nil {
				fresh, m, e := s.review()
				if e != nil || fresh.Proof != previous.Proof || domain.Key("thread", session.Thread) == previous.Proof.Thread {
					return domain.ErrStale
				}
				current, e := s.approval(fresh, m)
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

// measuredTurn is shared by the portable tickets. The caller supplies a
// ticket-specific review check and a durable, single-use pre-turn claim.
// Scope, CLI, account, usage and completion checks stay on the trusted path.
func (s state) measuredTurn(ctx context.Context, w Worker, req agent.Request, now time.Time, previous *record) (record, Report, error) {
	var empty record
	role, input, deadline := req.Scope.Role, req.Scope.Input, req.Deadline
	if w == nil || req.Checkpoint == nil || req.MaxTokens == nil || *req.MaxTokens < 1 || *req.MaxTokens > MaxTokens ||
		!domain.Digest(s.req.CLI) || !domain.Digest(s.req.Account) || !domain.Digest(s.req.Salt) {
		return empty, Report{}, domain.ErrDenied
	}
	// The profile check can take time. Recheck the journal just before the
	// exclusive claim, even if the original open saw a consistent directory.
	checkpoint := req.Checkpoint
	req.Checkpoint = func(session agent.Session) error {
		if err := s.journalOrder(); err != nil {
			return err
		}
		return checkpoint(session)
	}
	ctx, stop := context.WithDeadline(ctx, deadline)
	defer stop()
	result, rep, e := call(ctx, w, s.req.CLI, agent.ScopedCall{Request: req, Salt: s.req.Salt, Binding: s.req.Account})
	if e != nil {
		return empty, rep, e
	}
	finished := time.Now().UTC()
	a := result.Session
	if a.Metrics == nil || result.Tokens == nil || *result.Tokens < 1 || *result.Tokens > *req.MaxTokens || !finished.Before(deadline) {
		return empty, rep, domain.ErrUnknown
	}
	proof := Turn{Role: role, Input: input, Thread: domain.Key("thread", a.Thread), Turn: domain.Key("turn", a.Turn), Server: a.Metrics.Server, Output: a.Metrics.Output, Tokens: *result.Tokens, Started: now, Completed: finished}
	if previous != nil && proof.Turn == previous.Proof.Turn {
		return empty, rep, domain.ErrStale
	}
	rec := record{proof, result.Output}
	if e = s.save(role+".json", rec); e != nil {
		return empty, rep, e
	}
	return rec, rep, nil
}

// Step writes a new record once. An already claimed turn is never retried.
// An answer survives interruption during projection and may be re-materialized
// only by byte-identical writes or by filling in missing files.
func (x Run) Step(ctx context.Context, pin, role string) (Checkpoint, Report, error) {
	var cp Checkpoint
	var report Report
	s, e := x.open(pin)
	if e != nil {
		return cp, report, e
	}
	defer s.Close()
	var prev *record
	var d decision
	input := pin
	switch role {
	case "spec":
	case "implement":
		spec, m, e := s.review()
		if e != nil {
			return cp, report, e
		}
		d, e = s.approval(spec, m)
		if e != nil {
			return cp, report, e
		}
		prev = &spec
		input = domain.Key(pin, d)
	default:
		return cp, report, domain.ErrInvalid
	}
	var rec record
	if _, err := s.Lstat(role + ".started"); errors.Is(err, os.ErrNotExist) {
		rec, report, e = s.generate(ctx, x.Worker, prev, d)
	} else {
		rec, e = s.checkRecord(role, input)
		report = Report{Basis: Basis, Stage: "recovered-without-turn"}
	}
	if e != nil {
		return cp, report, e
	}
	if role == "spec" {
		b, e := s.render(s.req, rec.Answer)
		if e != nil {
			return cp, report, e
		}
		if e = s.Mkdir("review", 0700); e != nil && !errors.Is(e, os.ErrExist) {
			return cp, report, domain.ErrCorrupt
		}
		for name, data := range b {
			if e = s.project("review/"+name, data); e != nil {
				return cp, report, e
			}
		}
	} else {
		src, e := candidate(rec.Answer)
		if e != nil {
			return cp, report, e
		}
		if e = s.project("main.go", src); e != nil {
			return cp, report, e
		}
	}
	cp, e = s.inspect()
	return cp, report, e
}

func (s state) project(name string, data []byte) error {
	if _, e := s.Lstat(name); errors.Is(e, os.ErrNotExist) {
		return s.write(name, data)
	}
	b, e := s.read(name)
	if e != nil || !bytes.Equal(b, data) {
		return domain.ErrCorrupt
	}
	return nil
}

func (x Run) Inspect(pin string) (Checkpoint, error) {
	s, e := x.open(pin)
	if e != nil {
		return Checkpoint{}, e
	}
	defer s.Close()
	return s.inspect()
}
func (s state) inspect() (Checkpoint, error) {
	spec, m, e := s.review()
	if e != nil {
		return Checkpoint{}, e
	}
	cp := Checkpoint{Basis: Basis, Ticket: s.item.External, Revision: s.item.Revision, Base: s.req.Base, Request: s.req.Digest(), Subject: subject(s.req, spec, m), Manifest: m, Status: "waiting_for_review", Spec: spec.Proof, Tokens: spec.Proof.Tokens}
	if _, e = s.Lstat("approval.json"); errors.Is(e, os.ErrNotExist) {
		return cp, nil
	}
	d, e := s.approval(spec, m)
	if e != nil {
		return Checkpoint{}, e
	}
	cp.Decision = d.ID
	cp.Status = "approved"
	if _, e = s.Lstat("implement.started"); errors.Is(e, os.ErrNotExist) {
		if !time.Now().Before(d.Expires) {
			cp.Status = "approval_expired"
		}
		return cp, nil
	}
	dev, e := s.checkRecord("implement", domain.Key(cp.Request, d))
	if e != nil {
		return Checkpoint{}, e
	}
	code, e := candidate(dev.Answer)
	if e != nil {
		return Checkpoint{}, e
	}
	disk, e := s.read("main.go")
	if e != nil || !bytes.Equal(code, disk) || spec.Proof.Thread == dev.Proof.Thread || spec.Proof.Turn == dev.Proof.Turn ||
		dev.Proof.Started.Before(d.Recorded) || !dev.Proof.Completed.Before(d.Expires) || dev.Proof.Tokens > MaxTokens-cp.Tokens {
		return Checkpoint{}, domain.ErrCorrupt
	}
	cp.Development = &dev.Proof
	cp.Candidate = domain.Hash(disk)
	cp.Tokens += dev.Proof.Tokens
	cp.Status = "waiting_for_independent_ci"
	return cp, nil
}
