package pilot

// The local profile accepts two strictly parsed literals. This compiler has
// no source, tool, reference, filename or environment parameter from an API.
import (
	"bytes"
	"context"
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/obahamondev/Minka/internal/domain"
)

// LocalSource is a closed generator for the temporary loopback service.
// FD 3 is already bound by the controller. FD 4 has one writer in its parent.
// There is no listen address, command, environment setting or URL to inject.
func LocalSource(p Plan) ([]byte, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	c := p.Acceptance[0]
	return format.Source([]byte(fmt.Sprintf(`package main

import (
 "encoding/json"
 "io"
 "net"
 "net/http"
 "os"
 "time"
)

func routes() http.Handler {
 return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
  if r.URL.Path != %q {
   http.NotFound(w,r)
   return
  }
  if r.Method != http.MethodGet {
   w.Header().Set("Allow",http.MethodGet)
   w.WriteHeader(http.StatusMethodNotAllowed)
   return
  }
  w.Header().Set("Content-Type","application/json")
  w.Header().Set("Cache-Control","no-store")
  json.NewEncoder(w).Encode(map[string]string{"status":%q})
 })
}

func main() {
 socket := os.NewFile(3,"loopback")
 parent := os.NewFile(4,"lifetime")
 if socket == nil || parent == nil { os.Exit(2) }
 ln,err:=net.FileListener(socket)
 if err!=nil { os.Exit(2) }
 socket.Close()
 addr,ok:=ln.Addr().(*net.TCPAddr)
 if !ok || addr.IP.String()!="127.0.0.1" { ln.Close(); os.Exit(2) }
 server:=&http.Server{Handler:routes(), ReadHeaderTimeout:2*time.Second, ReadTimeout:3*time.Second,WriteTimeout:3*time.Second,IdleTimeout:5*time.Second,MaxHeaderBytes:8192}
 time.AfterFunc(180*time.Second,func(){server.Close()})
 go func(){io.Copy(io.Discard,parent);server.Close()}()
 if err:=server.Serve(ln);err!=nil && err!=http.ErrServerClosed { os.Exit(1) }
}
`, strings.TrimPrefix(c.Request, "GET "), c.Status)))
}

// LocalTests are projected only from the original requirement. Neither the
// implementation nor the creator can supply test assertions.
func LocalTests(item domain.Item) ([]byte, error) {
	checks, err := Contract(item)
	if err != nil {
		return nil, err
	}
	var s strings.Builder
	s.WriteString("package main\nimport(\"testing\";\"net/http/httptest\";\"encoding/json\")\n")
	for _, a := range checks {
		verb, path, _ := strings.Cut(a.Request, " ")
		fmt.Fprintf(&s, `func %s(t *testing.T) {
 w:=httptest.NewRecorder()
 routes().ServeHTTP(w,httptest.NewRequest(%q,%q,nil))
 if w.Code!=%d {t.Fatalf("status %%d",w.Code)}
`, a.Check, verb, path, a.Code)
		if a.Status != "" {
			fmt.Fprintf(&s, `var body map[string]string
 if w.Header().Get("Content-Type")!="application/json" || w.Header().Get("Cache-Control")!="no-store" || json.Unmarshal(w.Body.Bytes(),&body)!=nil || len(body)!=1 || body["status"]!=%q {t.Fatal("unexpected readiness response")}
`, a.Status)
		}
		if a.Code == 405 {
			s.WriteString("if w.Header().Get(\"Allow\")!=\"GET\"{ t.Fatal(\"missing or wrong Allow header\") }\n")
		}
		s.WriteString("}\n")
	}
	return format.Source([]byte(s.String()))
}

// LocalCheckout is always a fresh, controller-owned repository. Reconstruct
// from the accepted grammar and compare HEAD before each independent check.
type LocalCheckout struct {
	r             Runner
	candidate     Candidate
	source, patch []byte
}

func CheckoutLocal(ctx context.Context, parent string, p Plan) (*LocalCheckout, error) {
	src, err := LocalSource(p)
	if err != nil {
		return nil, err
	}
	if !filepath.IsAbs(parent) {
		return nil, domain.ErrInvalid
	}
	dir, err := os.MkdirTemp(parent, "check-")
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			os.RemoveAll(dir)
		}
	}()
	r, err := New(filepath.Join(dir, "src"))
	if err != nil {
		return nil, err
	}
	r.Cache = filepath.Join(parent, "go-cache")
	c, err := r.commit(ctx, p.Ticket, src)
	if err != nil {
		return nil, err
	}
	patch, err := os.ReadFile(filepath.Join(r.Dir, "candidate.patch"))
	if err != nil || domain.Hash(patch) != c.Diff {
		return nil, domain.ErrCorrupt
	}
	x := &LocalCheckout{r: r, candidate: c, source: src, patch: patch}
	if err = x.verify(ctx, c); err != nil {
		return nil, err
	}
	ok = true
	return x, nil
}
func (c *LocalCheckout) Close() error {
	if c.r.Dir == "" {
		return nil
	}
	root := filepath.Dir(c.r.Dir)
	c.r.Dir = ""
	return os.RemoveAll(root)
}
func (c *LocalCheckout) Candidate() (Candidate, []byte) {
	v := c.candidate
	v.Files = map[string]string{"main.go": domain.Hash(c.source)}
	return v, bytes.Clone(c.patch)
}
func (c *LocalCheckout) verify(ctx context.Context, pin Candidate) error {
	if c.r.Dir == "" || !domain.SHA(pin.Head) || domain.Key(pin) != domain.Key(c.candidate) {
		return domain.ErrStale
	}
	sha, err := c.r.head(ctx)
	if err != nil || sha != pin.Head {
		return domain.ErrStale
	}
	for file, expected := range map[string][]byte{"main.go": c.source, "go.mod": []byte(Module)} {
		got, err := os.ReadFile(filepath.Join(c.r.Dir, file))
		if err != nil || !bytes.Equal(got, expected) {
			return domain.ErrCorrupt
		}
		blob, err := c.r.command(ctx, "git", "show", "HEAD:"+file)
		if err != nil || !bytes.Equal(blob, expected) {
			return domain.ErrCorrupt
		}
	}
	return nil
}
func (c *LocalCheckout) Build(ctx context.Context, pin Candidate) (Receipt, []byte, error) {
	if err := c.verify(ctx, pin); err != nil {
		return Receipt{}, nil, err
	}
	rec, _, err := c.r.execute(ctx, pin, "build", "build", "-p=2", "-trimpath", "-buildvcs=false", "-mod=readonly", "-ldflags=-s -w", "-o", "service", "main.go")
	if err != nil {
		return rec, nil, err
	}
	b, err := os.ReadFile(filepath.Join(c.r.Dir, "service"))
	if err != nil || len(b) < 1000 || len(b) > 32<<20 {
		return rec, nil, domain.ErrCorrupt
	}
	if err = c.verify(ctx, pin); err != nil {
		return rec, nil, err
	}
	return rec, b, nil
}
func (c *LocalCheckout) QA(ctx context.Context, pin Candidate, item domain.Item, expected string) (Receipt, error) {
	if err := c.verify(ctx, pin); err != nil {
		return Receipt{}, err
	}
	b, err := LocalTests(item)
	if err != nil || domain.Hash(b) != expected {
		return Receipt{}, domain.ErrCorrupt
	}
	checks, err := Contract(item)
	if err != nil {
		return Receipt{}, err
	}
	if err = os.WriteFile(filepath.Join(c.r.Dir, "acceptance_test.go"), b, 0600); err != nil {
		return Receipt{}, err
	}
	rec, log, err := c.r.execute(ctx, pin, "qa", "test", "-p=2", "-json", "-trimpath", "-count=1", "-timeout=20s", "-mod=readonly", "main.go", "acceptance_test.go")
	if err != nil {
		return rec, err
	}
	if err = c.verify(ctx, pin); err != nil {
		return rec, err
	}
	rec.Passed, err = VerifyResults(log, checks)
	return rec, err
}

// LocalTools proves that the offline build uses the installed compiler that
// matches the packaged operator. No module resolution or network is involved.
func LocalTools(ctx context.Context, parent string) (string, error) {
	if !filepath.IsAbs(parent) {
		return "", domain.ErrInvalid
	}
	dir, err := os.MkdirTemp(parent, "tools-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	r, err := New(filepath.Join(dir, "base"))
	if err != nil {
		return "", err
	}
	r.Cache = filepath.Join(parent, "go-cache")
	out, err := r.command(ctx, "go", "version")
	if err != nil || strings.TrimSpace(string(out)) != "go version "+runtime.Version()+" "+runtime.GOOS+"/"+runtime.GOARCH {
		return "", domain.ErrDenied
	}
	if _, err = r.command(ctx, "git", "version"); err != nil {
		return "", err
	}
	return r.initialize(ctx)
}
