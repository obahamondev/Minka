package portable

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/obahamondev/Minka/internal/agent"
	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/domain"
)

type Request struct {
	Basis, Base, Ticket, Tests, Policy, Model, CLI, Salt, Account string
}

func (r Request) Digest() string { return domain.Key("pilot-request", r) }
func (r Request) valid(c contract) bool {
	return r.Basis == Basis && domain.SHA(r.Base) && r.Ticket == TicketHash && r.Tests == domain.Hash(c.tests) &&
		r.Policy == policyDigest() && domain.ID(r.Model) && domain.Digest(r.CLI) && domain.Digest(r.Salt) && domain.Digest(r.Account)
}

type Turn struct {
	Role, Input, Thread, Turn, Server, Output string
	Tokens                                    int64
	Started, Completed                        time.Time
}
type record struct {
	Proof  Turn
	Answer json.RawMessage
}
type decision struct {
	Subject, Manifest, ID string
	Recorded, Expires     time.Time
}
type state struct {
	*os.Root
	contract
	req Request
}

// The directory is local operator custody. Untrusted model code is never
// run on this host. Exclusive claims survive a crash and require manual
// reconciliation, including an indeterminate turn that returned no answer.
func openState(path string, create bool) (*os.Root, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || path == "/" {
		return nil, domain.ErrDenied
	}
	if create {
		if e := os.Mkdir(path, 0700); e != nil {
			return nil, domain.ErrConflict
		}
	}
	info, e := os.Lstat(path)
	if e != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		return nil, domain.ErrDenied
	}
	root, e := os.OpenRoot(path)
	if e != nil {
		return nil, domain.ErrDenied
	}
	return root, nil
}
func (s state) write(name string, data []byte) error {
	f, e := s.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return domain.ErrConflict
	}
	_, e = f.Write(data)
	if e == nil {
		e = f.Sync()
	}
	if end := f.Close(); e != nil || end != nil {
		return domain.ErrUnknown
	}
	// Persist the directory entry before sending any billable operation.
	dir, e := s.Open(filepath.Dir(name))
	if e != nil {
		return domain.ErrUnknown
	}
	defer dir.Close()
	if dir.Sync() != nil {
		return domain.ErrUnknown
	}
	return nil
}
func (s state) save(name string, v any) error {
	b, e := json.Marshal(v)
	if e != nil || domain.Sensitive(b) {
		return domain.ErrInvalid
	}
	return s.write(name, append(b, '\n'))
}
func (s state) read(name string) ([]byte, error) {
	info, e := s.Lstat(name)
	if e != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() > 256<<10 {
		return nil, domain.ErrCorrupt
	}
	f, e := s.Open(name)
	if e != nil {
		return nil, domain.ErrCorrupt
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, 257<<10))
	if e != nil || len(b) > 256<<10 || domain.Sensitive(b) {
		return nil, domain.ErrCorrupt
	}
	return b, nil
}
func (s state) load(name string, v any) error {
	b, e := s.read(name)
	if e != nil || domain.Strict(b, v) != nil {
		return domain.ErrCorrupt
	}
	return nil
}

type Run struct {
	Worker Worker
	State  string
	Ticket []byte
}

// Prepare binds the exact parent, ticket, policy, binary, model and account.
// Only the private state contains the salted account binding.
func (x Run) Prepare(ctx context.Context, base, model string) (string, Report, error) {
	c, e := loadContract(x.Ticket)
	if e != nil || !domain.SHA(base) || x.Worker == nil {
		return "", Report{}, domain.ErrInvalid
	}
	if _, e = os.Lstat(x.State); !errors.Is(e, os.ErrNotExist) {
		return "", Report{}, domain.ErrConflict
	}
	report, e := Probe(ctx, x.Worker, model)
	if e != nil {
		return "", report, e
	}
	r := Request{Basis: Basis, Base: base, Ticket: TicketHash, Tests: domain.Hash(c.tests), Policy: policyDigest(), Model: model, CLI: report.CLI, Salt: report.App.Salt, Account: report.App.AccountBinding}
	if !r.valid(c) {
		return "", report, domain.ErrDenied
	}
	root, e := openState(x.State, true)
	if e != nil {
		return "", report, e
	}
	defer root.Close()
	s := state{Root: root, contract: c, req: r}
	if e = s.save("request.json", r); e != nil {
		return "", report, e
	}
	return r.Digest(), report, nil
}

func (x Run) open(pin string) (state, error) {
	c, e := loadContract(x.Ticket)
	if e != nil || !domain.Digest(pin) {
		return state{}, domain.ErrInvalid
	}
	root, e := openState(x.State, false)
	if e != nil {
		return state{}, e
	}
	s := state{Root: root, contract: c}
	if s.load("request.json", &s.req) != nil || !s.req.valid(c) || s.req.Digest() != pin {
		root.Close()
		return state{}, domain.ErrStale
	}
	if err := s.journalOrder(); err != nil {
		root.Close()
		return state{}, err
	}
	return s, nil
}

var receiptName = regexp.MustCompile(`^(portable|catalog|review)-[1-9][0-9]*-[1-9][0-9]*\.json$`)

// journalOrder detects evidence left behind by a missing claim. A missing
// projection can be regenerated from its answer. A missing claim must never
// cause another model call just because the corresponding marker vanished.
// This check supplements exclusive writes under trusted operator custody.
func (s state) journalOrder() error {
	dir, err := s.Open(".")
	if err != nil {
		return domain.ErrCorrupt
	}
	defer dir.Close()
	var spec, answer, review, approval, dev, result, delivery bool
	for {
		names, err := dir.Readdirnames(64)
		for _, name := range names {
			switch name {
			case "spec.started":
				spec = true
			case "spec.json":
				answer = true
			case "review":
				review = true
			case "approval.json":
				approval = true
			case "implement.started":
				dev = true
			case "implement.json":
				result = true
			case "candidate", "main.go", "cat18.binding":
				delivery = true
			default:
				if receiptName.MatchString(name) {
					delivery = true
				}
			}
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return domain.ErrCorrupt
		}
	}
	if answer && !spec || (review || approval) && !answer || dev && !approval || result && !dev || delivery && !result {
		return domain.ErrCorrupt
	}
	return nil
}

func (s state) checkRecord(role, input string) (record, error) {
	var rec record
	var claim struct {
		Input   string
		Started time.Time
	}
	if s.load(role+".started", &claim) != nil || claim.Input != input || s.load(role+".json", &rec) != nil {
		return record{}, domain.ErrUnknown
	}
	p := rec.Proof
	if p.Role != role || p.Input != input || p.Started.IsZero() || !claim.Started.Equal(p.Started) || p.Completed.Before(p.Started) ||
		p.Completed.After(time.Now().UTC()) || p.Completed.Sub(p.Started) > 30*time.Minute || p.Output != agent.AnswerDigest(rec.Answer) ||
		!domain.Digest(p.Output) || !domain.Digest(p.Server) || !domain.Digest(p.Thread) || !domain.Digest(p.Turn) || p.Tokens < 1 || p.Tokens > MaxTokens {
		return record{}, domain.ErrCorrupt
	}
	return rec, nil
}
func (s state) review() (record, string, error) {
	spec, e := s.checkRecord("spec", s.req.Digest())
	if e != nil {
		return record{}, "", e
	}
	bundle, e := s.render(s.req, spec.Answer)
	if e != nil {
		return record{}, "", e
	}
	for name, want := range bundle {
		got, e := s.read("review/" + name)
		if e != nil || !bytes.Equal(got, want) {
			return record{}, "", domain.ErrCorrupt
		}
	}
	return spec, manifest(bundle), nil
}
func manifest(b artifacts.Bundle) string { return domain.Hash(b["review-manifest.json"]) }
func subject(r Request, spec record, m string) string {
	return domain.Key("portable.approve.v1", r.Digest(), spec.Proof, m)
}
func (s state) approval(spec record, m string) (decision, error) {
	var d decision
	if s.load("approval.json", &d) != nil || !domain.Digest(d.ID) || d.Subject != subject(s.req, spec, m) || d.Manifest != m ||
		d.Recorded.Before(spec.Proof.Completed) || d.Recorded.After(time.Now().UTC()) || !d.Expires.Equal(expiry(spec, d.Recorded)) || !d.Expires.After(d.Recorded) {
		return decision{}, domain.ErrStale
	}
	return d, nil
}
func expiry(spec record, t time.Time) time.Time {
	max := spec.Proof.Started.Add(30 * time.Minute)
	if t.Add(15 * time.Minute).Before(max) {
		return t.Add(15 * time.Minute)
	}
	return max
}

// Approve is an explicit trusted-operator command, never a model tool. It
// requires both the decision subject and independently reviewed manifest.
func (x Run) Approve(pin, accept, digest, id string) (time.Time, error) {
	s, e := x.open(pin)
	if e != nil {
		return time.Time{}, e
	}
	defer s.Close()
	spec, m, e := s.review()
	if e != nil {
		return time.Time{}, e
	}
	if m != digest || accept != subject(s.req, spec, m) || !domain.ID(id) || domain.Sensitive([]byte(id)) {
		return time.Time{}, domain.ErrDenied
	}
	now := time.Now().UTC()
	d := decision{Subject: accept, Manifest: m, ID: domain.Key("decision", pin, id), Recorded: now, Expires: expiry(spec, now)}
	if !d.Expires.After(now) {
		return time.Time{}, domain.ErrStale
	}
	return d.Expires, s.save("approval.json", d)
}
