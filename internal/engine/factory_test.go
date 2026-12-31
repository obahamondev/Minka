package engine

import (
	"context"
	"errors"
	"github.com/obahamondev/Minka/internal/agent"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/store"
	"github.com/obahamondev/Minka/internal/tracker"
	"io"
	"net/http"
	"strings"
	"testing"
)

type catalogRuntime struct{ scriptedRuntime }

func (catalogRuntime) Capabilities() agent.Capabilities { return agent.Codex{}.Capabilities() }

// A single synthetic issue exercises real admission, scope checks and
// dispatch. No live model, repository write or release authority is used.
func TestBoundProject(t *testing.T) {
	p, w := sampleProject(t)
	c, other := setup(t, "green")
	db, ctx := c.State.(*store.DB), t.Context()
	const issue = `{"id":900,"number":7,"state":"open","title":"Lookup","body":"Find one item","labels":[{"name":"ready"}],"repository_url":"https://api.github.com/repos/example/catalog","html_url":"https://github.com/example/catalog/issues/7","updated_at":"2026-01-01T00:00:00Z","issue_dependencies_summary":{"blocked_by":0}}`
	client := tracker.Client{Binding: p.Source, PublicRead: true, Transport: checkTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" || r.URL.Host != "api.github.com" {
			t.Fatal(r.Method, r.URL)
		}
		body := issue
		switch r.URL.Path {
		case "/repos/example/catalog/issues":
			body = "[" + body + "]"
		case "/repos/example/catalog/issues/7":
		default:
			t.Fatal(r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
	})}
	permits := 0
	ops := Services{State: db, Objects: c.Objects, Tickets: client, Repository: client, Runtime: catalogRuntime{},
		PermitTurn: func(_ context.Context, l store.Lease) error {
			permits++
			if l.Node.ID != "triage" {
				return domain.ErrDenied
			}
			return nil
		},
		VerifyDecision: func(context.Context, store.Decision, store.Wait) error { return domain.ErrDenied },
		Materialize:    func(context.Context, agent.Scope, []byte, *Step) error { return domain.ErrDenied },
		Check: func(context.Context, QualityRequest) (QualityReport, []byte, error) {
			return QualityReport{}, nil, domain.ErrDenied
		},
	}
	denied := ops
	denied.PermitTurn = nil
	if _, e := p.Bind(w, denied); e == nil {
		t.Fatal("missing authority")
	}
	denied = ops
	denied.Repository.Binding.Scope = "other/repo"
	if _, e := p.Bind(w, denied); e == nil {
		t.Fatal("wrong repository")
	}
	f, e := p.Bind(w, ops)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = f.Advance(ctx, other, ""); !errors.Is(e, domain.ErrStale) {
		t.Fatal("unrelated project admitted", e)
	}
	if _, n, e := f.Poll(ctx); e != nil || n != 1 {
		t.Fatal("poll", n, e)
	}
	r, e := db.Current(ctx, domain.Ref{Binding: p.Source.ID, Native: "900"})
	if e != nil || permits != 0 {
		t.Fatal("unexpected dispatch", e)
	}
	p.Review.Reviewers[0]++
	drift, e := p.Bind(w, ops)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = drift.Advance(ctx, r.ID, "triage"); !errors.Is(e, domain.ErrStale) {
		t.Fatal("changed policy adopted prior work", e)
	}
	w.Nodes[0].ID = "tampered"
	after, e := f.Advance(ctx, r.ID, "triage")
	if e != nil || permits != 1 || after.Records["triage"].State != "succeeded" || after.Usage.Tokens == nil || *after.Usage.Tokens != 7 {
		t.Fatal("triage", permits, e)
	}
	if _, e = f.Advance(ctx, r.ID, "spec"); !errors.Is(e, domain.ErrDenied) || permits != 2 {
		t.Fatal("denied role", e)
	}
	attempts, e := db.Attempts(ctx, r.ID)
	if e != nil || len(attempts) != 3 || !attempts[1].TurnObserved || attempts[2].TurnObserved || attempts[2].State != "blocked" {
		t.Fatal("counted a denied turn", e)
	}
}
