package pilot

import (
	"bytes"
	"github.com/obahamondev/Minka/internal/domain"
	"os"
	"testing"
)

func TestTicketToCode(t *testing.T) {
	b, e := os.ReadFile("../../testdata/health.json")
	if e != nil {
		t.Fatal(e)
	}
	var i domain.Item
	if e = domain.Strict(b, &i); e != nil {
		t.Fatal(e)
	}
	budget := domain.Budget{Turns: 5, Attempts: 1, Seconds: 60}
	i.Body = "GET /ready returns 200 with a JSON status of healthy"
	p, e := Specify(i, budget)
	if e != nil {
		t.Fatal(e)
	}
	src, e := Source(p)
	if e != nil || !bytes.Contains(src, []byte("GET /ready")) || !bytes.Contains(src, []byte("healthy")) {
		t.Fatal(e)
	}
	i.Body += "; echo unexpected"
	if _, e = Specify(i, budget); e == nil {
		t.Fatal("unsafe input accepted")
	}
	p.Architecture.Rollback = ""
	if _, e = Source(p); e == nil {
		t.Fatal("missing rollback accepted")
	}
	if _, e = VerifyResults([]byte("{\"Action\":\"pass\",\"Test\":\"TestReadiness\"}"), p.Acceptance); e == nil {
		t.Fatal("missing tests accepted")
	}
}
