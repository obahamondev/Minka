package console

import (
	"strings"
	"testing"

	"github.com/obahamondev/Minka/internal/catalogspec"
	"github.com/obahamondev/Minka/internal/catalogwork"
	"github.com/obahamondev/Minka/internal/domain"
)

func TestCatalogArchiveDraft(t *testing.T) {
	answer := []byte(`{"Summary":"A signed-in owner stores items and text files.","Outcome":"An owner finds a private item after a reload.","Decision":"Serve requests from the same origin.","Alternative":"An external API requires cross origin handling."}`)
	b, e := catalogspec.Compile(strings.Repeat("c", 40), domain.Key("preview"), catalogwork.Paths(), answer)
	if e != nil {
		t.Fatal(e)
	}
	draft, e := catalogDraft(b)
	if e != nil || !draft.valid() || len(draft.Criteria) != 18 || !strings.HasPrefix(draft.Criteria[17], "AC-18 · ") ||
		!strings.Contains(draft.Context, "Supabase") || !strings.Contains(strings.Join(draft.Requirements, " "), "GET /ready") {
		t.Fatal("catalog draft did not retain the scope", e)
	}
	delete(b, "architecture.json")
	if _, e = catalogDraft(b); e == nil {
		t.Fatal("missing design accepted")
	}
}
