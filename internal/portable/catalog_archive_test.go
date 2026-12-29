package portable

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
)

// These values exercise only ordering and arithmetic. They are deliberately
// insufficient to represent a receipt, approval, model claim or CI result.
func TestCatalogTurnOrderAndAccounting(t *testing.T) {
	start := time.Now().UTC().Add(-time.Hour)
	k := func(s string) string { return domain.Key("test", s) }
	prior := Checkpoint{Spec: Turn{Thread: k("prior-spec-thread"), Turn: k("prior-spec-turn")}, Development: &Turn{Thread: k("prior-dev-thread"), Turn: k("prior-dev-turn")}}
	unit := func(role string, offset int) Turn {
		b := start.Add(time.Minute * time.Duration(offset))
		return Turn{Role: role, Thread: k(role + "-thread"), Turn: k(role + "-turn"), Server: k("server"), Output: k(role + "-output"), Tokens: 14, Started: b, Completed: b.Add(time.Minute)}
	}
	initial := func() CatalogArchive {
		var a CatalogArchive
		a.Request = k("request")
		a.Spec = unit("spec", 0)
		a.Spec.Input = a.Request
		a.Approved = start.Add(2 * time.Minute)
		a.Expires = start.Add(17 * time.Minute)
		d := unit("implement", 3)
		d.Input = domain.Key("cat18.dev.v1", a.Request, decision{Recorded: a.Approved, Expires: a.Expires})
		a.Development = &d
		a.Tokens = 28
		return a
	}
	first, last := start.Add(-time.Hour), start.Add(12*time.Minute)
	a := initial()
	if !a.consistentTurns(prior, first, last) || a.Valid(Archive{}) {
		t.Fatal("only chronology should validate")
	}
	for name, mutate := range map[string]func(*CatalogArchive){
		"duplicate thread":    func(a *CatalogArchive) { a.Development.Thread = a.Spec.Thread },
		"prior turn":          func(a *CatalogArchive) { a.Spec.Turn = prior.Development.Turn },
		"decision":            func(a *CatalogArchive) { a.Decision = k("other") },
		"out of order":        func(a *CatalogArchive) { a.Development.Started = start },
		"unmetered":           func(a *CatalogArchive) { a.Spec.Tokens = 0; a.Tokens = 14 },
		"over budget":         func(a *CatalogArchive) { a.Development.Tokens = MaxTokens; a.Tokens = MaxTokens + 14 },
		"double counted":      func(a *CatalogArchive) { a.Tokens *= 2 },
		"expired":             func(a *CatalogArchive) { a.Development.Completed = a.Expires },
		"missing development": func(a *CatalogArchive) { a.Development = nil },
	} {
		v := initial()
		mutate(&v)
		if v.consistentTurns(prior, first, last) {
			t.Error(name)
		}
	}
	if a.consistentTurns(prior, last, last) || a.consistentTurns(prior, first, first) {
		t.Error("CI chronology")
	}
}

func TestCatalogReadRequiresPriorPair(t *testing.T) {
	x, cp := SyntheticJournal(t)
	target := domain.Key("test target")
	data, e := x.Export(cp.Request, cp.Manifest, target)
	if e != nil {
		t.Fatal(e)
	}
	prior, _, e := Receive(x.Ticket, data, domain.Hash(data), cp.Request, cp.Manifest, target)
	if e != nil || !prior.Valid() || prior.CI != nil {
		t.Fatal(e)
	}
	run := CatalogRun{Pilot: x, Worker: forbidCatalogWorker{t}}
	_, b, e := run.ReadCatalog(t.Context(), prior, domain.Key("request"), domain.Key("manifest"), domain.Key("inventory"), Actions{SHA: strings.Repeat("b", 40), Run: 1, Attempt: 1})
	if !errors.Is(e, domain.ErrDenied) || b != nil {
		t.Fatal("accepted pilot without Actions", e)
	}
}
