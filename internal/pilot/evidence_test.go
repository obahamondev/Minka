package pilot

import (
	"github.com/obahamondev/Minka/internal/domain"
	"path/filepath"
	"testing"
)

func TestIndependentCandidate(t *testing.T) {
	ctx := t.Context()
	data := []byte("package main\nfunc main(){}\n")
	dir := t.TempDir()
	ticket := domain.Key("trial")
	c, patch, e := Record(ctx, filepath.Join(dir, "snapshot"), ticket, map[string][]byte{"main.go": data})
	if e != nil || !domain.SHA(c.Head) || c.Diff != domain.Hash(patch) || c.Files["main.go"] != domain.Hash(data) || c.Base == c.Head {
		t.Fatal(c, e)
	}
	for _, changes := range []map[string][]byte{{"main.go": data, "test.go": data}, {"main.go": nil}, {".github/workflows/build.yaml": data}} {
		if _, _, e = Record(ctx, filepath.Join(dir, "denied"), ticket, changes); e == nil {
			t.Fatal("accepted out of scope diff")
		}
	}
}
func TestCompleteResults(t *testing.T) {
	checks := []Criterion{{Check: "A"}, {Check: "B"}}
	passA := `{"Action":"pass","Test":"A"}`
	passB := `{"Action":"pass","Test":"B"}`
	done := `{"Action":"pass"}`
	if n, e := VerifyResults([]byte(passA+passB+done), checks); e != nil || n != 2 {
		t.Fatal(n, e)
	}
	for _, log := range []string{passA + passB, passA + passA + passB + done, done + passA + passB, passA + done, passA + passB + done + done, passA + passB + `{"Action":"fail"}` + done} {
		if _, e := VerifyResults([]byte(log), checks); e == nil {
			t.Fatal(log)
		}
	}
}
