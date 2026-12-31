package pilot

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
)

func TestLocalSourceAndIndependentCheckout(t *testing.T) {
	i := domain.Item{Ref: domain.Ref{Binding: "local", Native: "one"}, Project: "lab", External: "L-1", Revision: "v1", Updated: time.Now(), Title: "Expose a health signal", Body: "GET /healthz returns 200 with a JSON status of ok", DependenciesKnown: true, State: "ready", Dispatchable: true}
	p, err := Specify(i, domain.Budget{Turns: 1, Attempts: 1, Seconds: 120})
	if err != nil {
		t.Fatal(err)
	}
	src, err := LocalSource(p)
	if err != nil || !bytes.Contains(src, []byte("net.FileListener")) || bytes.Contains(src, []byte("ListenAndServe")) {
		t.Fatal("listener must be inherited", err)
	}
	adapter, material, err := ServiceSource(p)
	if err != nil || material.CandidateSource != domain.Hash(src) || material.Source != domain.Hash(adapter) ||
		material.Path != "/healthz" || bytes.Contains(adapter, []byte("FileListener")) ||
		!bytes.Contains(adapter, []byte("http://127.0.0.1:8080/healthz")) || bytes.Contains(adapter, []byte("ProxyFromEnvironment")) {
		t.Fatal("service adapter", err)
	}
	handler := src[bytes.Index(src, []byte("func routes()")):bytes.Index(src, []byte("\nfunc main()"))]
	if !bytes.Contains(adapter, handler) || material.Handler != domain.Hash(handler) || domain.Hash(adapter) == domain.Hash(src) {
		t.Fatal("service changed the candidate handler or concealed its adapter")
	}
	tests, err := LocalTests(i)
	if err != nil || !bytes.Contains(tests, []byte("no-store")) {
		t.Fatal(err)
	}
	ctx := t.Context()
	parent := t.TempDir()
	base, err := LocalTools(ctx, parent)
	if err != nil {
		t.Fatal(err)
	}
	a, err := CheckoutLocal(ctx, parent, p)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := CheckoutLocal(ctx, parent, p)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	pin, patch := a.Candidate()
	if pin.Base != base || pin.Diff != domain.Hash(patch) || a.r.Dir == b.r.Dir || b.verify(ctx, pin) != nil {
		t.Fatal("reconstruction mismatch")
	}
	changed := p
	changed.Acceptance = append([]Criterion(nil), p.Acceptance...)
	changed.Acceptance[0].Status = "different"
	if _, _, _, err = b.ServiceBinary(ctx, pin, changed); !errors.Is(err, domain.ErrCorrupt) {
		t.Fatal("different service handler")
	}
	changed.Acceptance[0].Request = "GET /ok?url=http://invalid"
	if _, _, err = ServiceSource(changed); !errors.Is(err, domain.ErrInvalid) {
		t.Fatal("unreviewed health address")
	}
	if _, err = b.QA(ctx, pin, i, domain.Hash(nil)); !errors.Is(err, domain.ErrCorrupt) {
		t.Fatal("test pin", err)
	}
	if err = os.WriteFile(filepath.Join(a.r.Dir, "main.go"), []byte("package main"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err = a.Build(ctx, pin); !errors.Is(err, domain.ErrCorrupt) {
		t.Fatal("mutated source", err)
	}
	pin.Files["main.go"] = domain.Hash(nil)
	if err = b.verify(ctx, pin); !errors.Is(err, domain.ErrStale) {
		t.Fatal("mutated candidate", err)
	}
	p.Acceptance[0].Status = "ok\");panic(0)"
	if _, err = LocalSource(p); err == nil {
		t.Fatal("code injection")
	}
}
