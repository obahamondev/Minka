package pilot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/phase"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type Candidate struct {
	Base, Head, Diff string
	Files            map[string]string
}
type Receipt struct {
	SHA, CommandHash, LogDigest, Toolchain string
	Exit, Passed                           int
	DurationMS                             int64
}
type Proof struct {
	Mode, Ticket, Spec string
	Candidate          Candidate
	Build, QA          Receipt
	Binary             string
	Result             string
}

func WriteJSON(path string, v any) error {
	b, e := json.MarshalIndent(v, "", "  ")
	if e != nil {
		return e
	}
	return os.WriteFile(path, append(b, '\n'), 0600)
}
func WriteSpec(dir string, p Plan) error {
	if e := p.Validate(); e != nil {
		return e
	}
	if e := os.WriteFile(filepath.Join(dir, "spec.md"), []byte(p.Markdown), 0600); e != nil {
		return e
	}
	for name, v := range map[string]any{"architecture": p.Architecture, "acceptance": p.Acceptance, "delivery-plan": p} {
		if e := WriteJSON(filepath.Join(dir, name+".json"), v); e != nil {
			return e
		}
	}
	return nil
}

type Runner struct{ Dir, Tools, Cache string }

// New creates an owned directory. Refuse existing paths even on replay.
// Recovery reconstructs trusted bytes in a new directory.
func New(dir string) (Runner, error) {
	abs, e := filepath.Abs(dir)
	if e != nil {
		return Runner{}, e
	}
	goexe, e := exec.LookPath("go")
	if e != nil {
		return Runner{}, e
	}
	goexe, e = filepath.EvalSymlinks(goexe)
	if e != nil {
		return Runner{}, e
	}
	cache := os.Getenv("GOCACHE")
	if !filepath.IsAbs(cache) {
		user, e := os.UserCacheDir()
		if e != nil {
			return Runner{}, e
		}
		cache = filepath.Join(user, "go-build")
	}
	if e = os.Mkdir(abs, 0700); e != nil {
		return Runner{}, fmt.Errorf("choose an unused output directory: %w", e)
	}
	return Runner{abs, filepath.Dir(goexe), cache}, nil
}

// The runner only executes fixed controller-owned operations on a synthetic
// module. It is deliberately unsuitable for work supplied by a provider.
func (r Runner) command(ctx context.Context, bin string, args ...string) ([]byte, error) {
	c, err := r.tool(ctx, bin, args...)
	if err != nil {
		return nil, err
	}
	return c.CombinedOutput()
}

func (r Runner) tool(ctx context.Context, bin string, args ...string) (*exec.Cmd, error) {
	if bin == "go" {
		bin = filepath.Join(r.Tools, "go")
	} else if bin == "git" {
		bin = "/usr/bin/git"
	} else {
		return nil, domain.ErrDenied
	}
	c := exec.CommandContext(ctx, bin, args...)
	c.WaitDelay = 2 * time.Second
	c.Dir = r.Dir
	c.Env = []string{"PATH=" + r.Tools + ":/usr/bin:/bin", "HOME=" + r.Dir, "GOCACHE=" + r.Cache, "GOTOOLCHAIN=local", "CGO_ENABLED=0", "GOPROXY=off", "GOSUMDB=off", "GOWORK=off", "GOENV=off", "GOTELEMETRY=off", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_AUTHOR_NAME=Minka", "GIT_COMMITTER_NAME=Minka", "GIT_AUTHOR_EMAIL=pilot@example.invalid", "GIT_COMMITTER_EMAIL=pilot@example.invalid", "GIT_AUTHOR_DATE=2026-01-01T00:00:00Z", "GIT_COMMITTER_DATE=2026-01-01T00:00:00Z"}
	return c, nil
}
func (r Runner) head(ctx context.Context) (string, error) {
	b, e := r.command(ctx, "git", "rev-parse", "HEAD")
	if e != nil {
		return "", e
	}
	sha := strings.TrimSpace(string(b))
	if !domain.SHA(sha) {
		return "", domain.ErrInvalid
	}
	return sha, nil
}
func (r Runner) Generate(ctx context.Context, p Plan) (Candidate, error) {
	var c Candidate
	src, e := Source(p)
	if e != nil {
		return c, e
	}
	return r.commit(ctx, p.Ticket, src)
}

// Record copies inert, inspected bytes into a new controller-owned Git
// repository. The caller never gets a Runner for this checkout. No worker
// .git directory, filters, hooks, commands or test files cross the boundary.
func Record(ctx context.Context, dir, ticket string, changes map[string][]byte) (Candidate, []byte, error) {
	if !domain.Digest(ticket) || phase.ValidateDiff(changes, []string{"main.go"}) != nil || len(changes["main.go"]) == 0 {
		return Candidate{}, nil, domain.ErrDenied
	}
	r, e := New(dir)
	if e != nil {
		return Candidate{}, nil, e
	}
	c, e := r.commit(ctx, ticket, changes["main.go"])
	if e != nil {
		return Candidate{}, nil, e
	}
	patch, e := os.ReadFile(filepath.Join(r.Dir, "candidate.patch"))
	if e != nil || domain.Hash(patch) != c.Diff {
		return Candidate{}, nil, domain.ErrCorrupt
	}
	return c, patch, nil
}

func (r Runner) initialize(ctx context.Context) (string, error) {
	if e := os.WriteFile(filepath.Join(r.Dir, "go.mod"), []byte(Module), 0600); e != nil {
		return "", e
	}
	for _, args := range [][]string{{"init", "--quiet", "--template=", "-b", "main"}, {"add", "go.mod"}, {"commit", "-qm", "Initialize sample Go module"}} {
		if _, e := r.command(ctx, "git", args...); e != nil {
			return "", e
		}
	}
	return r.head(ctx)
}
func (r Runner) commit(ctx context.Context, ticket string, src []byte) (Candidate, error) {
	var c Candidate
	var e error
	if c.Base, e = r.initialize(ctx); e != nil {
		return c, e
	}
	if _, e = r.command(ctx, "git", "switch", "-qc", "candidate/"+ticket[7:23]); e != nil {
		return c, e
	}
	if e = os.WriteFile(filepath.Join(r.Dir, "main.go"), src, 0600); e != nil {
		return c, e
	}
	if _, e = r.command(ctx, "git", "add", "main.go"); e != nil {
		return c, e
	}
	if _, e = r.command(ctx, "git", "commit", "-qm", "Implement local readiness contract"); e != nil {
		return c, e
	}
	if c.Head, e = r.head(ctx); e != nil {
		return c, e
	}
	diff, e := r.command(ctx, "git", "diff", "--binary", c.Base, c.Head)
	if e != nil {
		return c, e
	}
	if len(diff) == 0 || domain.Sensitive(diff) {
		return c, domain.ErrInvalid
	}
	c.Diff = domain.Hash(diff)
	c.Files = map[string]string{"main.go": domain.Hash(src)}
	if e = os.WriteFile(filepath.Join(r.Dir, "candidate.patch"), diff, 0600); e != nil {
		return c, e
	}
	return c, WriteJSON(filepath.Join(r.Dir, "candidate.json"), c)
}
func (r Runner) checkSource(ctx context.Context, p Plan, c Candidate) error {
	sha, e := r.head(ctx)
	if e != nil {
		return e
	}
	if sha != c.Head {
		return domain.ErrStale
	}
	src, e := Source(p)
	if e != nil {
		return e
	}
	if domain.Hash(src) != c.Files["main.go"] {
		return domain.ErrCorrupt
	}
	for name, want := range map[string][]byte{"main.go": src, "go.mod": []byte(Module)} {
		got, e := os.ReadFile(filepath.Join(r.Dir, name))
		if e != nil || !bytes.Equal(got, want) {
			return domain.ErrCorrupt
		}
	}
	return nil
}
func (r Runner) execute(ctx context.Context, c Candidate, stage string, args ...string) (Receipt, []byte, error) {
	start := time.Now()
	output, e := r.command(ctx, "go", args...)
	receipt := Receipt{SHA: c.Head, Toolchain: runtime.Version(), CommandHash: domain.Key("go", args, runtime.Version()), LogDigest: domain.Hash(output), DurationMS: time.Since(start).Milliseconds()}
	if err := os.WriteFile(filepath.Join(r.Dir, stage+".log"), output, 0600); err != nil {
		return receipt, nil, err
	}
	if e != nil {
		receipt.Exit = -1
		var exit *exec.ExitError
		if errors.As(e, &exit) {
			receipt.Exit = exit.ExitCode()
		}
		return receipt, output, fmt.Errorf("%s failed, see %s.log: %w", stage, stage, e)
	}
	return receipt, output, nil
}
func (r Runner) Build(ctx context.Context, p Plan, c Candidate) (Receipt, string, error) {
	if e := r.checkSource(ctx, p, c); e != nil {
		return Receipt{}, "", e
	}
	receipt, _, e := r.execute(ctx, c, "build", "build", "-trimpath", "-buildvcs=false", "-mod=readonly", "-o", "service", "main.go")
	if e != nil {
		return receipt, "", e
	}
	b, e := os.ReadFile(filepath.Join(r.Dir, "service"))
	if e != nil || len(b) == 0 {
		return receipt, "", domain.ErrCorrupt
	}
	return receipt, domain.Hash(b), nil
}
func (r Runner) Test(ctx context.Context, p Plan, c Candidate) (Receipt, error) {
	return r.TestAgainst(ctx, p, p, c)
}
func (r Runner) TestAgainst(ctx context.Context, generated, p Plan, c Candidate) (Receipt, error) {
	if e := r.checkSource(ctx, generated, c); e != nil {
		return Receipt{}, e
	}
	tests, e := Tests(p)
	if e != nil {
		return Receipt{}, e
	}
	if e = os.WriteFile(filepath.Join(r.Dir, "acceptance_test.go"), tests, 0600); e != nil {
		return Receipt{}, e
	}
	receipt, output, e := r.execute(ctx, c, "test", "test", "-json", "-count=1", "-mod=readonly", "main.go", "acceptance_test.go")
	if e != nil {
		return receipt, e
	}
	receipt.Passed, e = VerifyResults(output, p.Acceptance)
	return receipt, e
}
func VerifyResults(output []byte, criteria []Criterion) (int, error) {
	passed := map[string]bool{}
	for _, c := range criteria {
		if _, dup := passed[c.Check]; dup || c.Check == "" {
			return 0, domain.ErrInvalid
		}
		passed[c.Check] = false
	}
	packagePassed := false
	d := json.NewDecoder(bytes.NewReader(output))
	for {
		var event struct{ Action, Test string }
		e := d.Decode(&event)
		if e == io.EOF {
			break
		}
		if e != nil || event.Action == "fail" || event.Action == "skip" {
			return 0, domain.ErrInvalid
		}
		if packagePassed {
			return 0, domain.ErrInvalid
		}
		if event.Action == "pass" {
			if event.Test == "" {
				packagePassed = true
				continue
			}
			if done, known := passed[event.Test]; !known || done {
				return 0, domain.ErrInvalid
			}
			passed[event.Test] = true
		}
	}
	for _, c := range criteria {
		if !packagePassed || !passed[c.Check] {
			return 0, domain.ErrInvalid
		}
	}
	if len(passed) == 0 {
		return 0, domain.ErrInvalid
	}
	return len(passed), nil
}
func Demo(ctx context.Context, item domain.Item, b domain.Budget, dir string, w io.Writer) (Proof, error) {
	proof := Proof{Mode: "local-template", Ticket: item.Ref.Key(), Result: "incomplete"}
	p, e := Specify(item, b)
	if e != nil {
		return proof, e
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(b.Seconds)*time.Second)
	defer cancel()
	r, e := New(dir)
	if e != nil {
		return proof, e
	}
	if e = WriteSpec(r.Dir, p); e != nil {
		return proof, e
	}
	proof.Spec = domain.Key(p)
	fmt.Fprintf(w, "spec     %s/spec.md (%d criteria)\n", dir, len(p.Acceptance))
	if proof.Candidate, e = r.Generate(ctx, p); e != nil {
		return proof, e
	}
	fmt.Fprintln(w, "develop ", proof.Candidate.Head)
	proof.Build, proof.Binary, e = r.Build(ctx, p, proof.Candidate)
	if e == nil {
		fmt.Fprintln(w, "build    exit 0", proof.Binary)
		proof.QA, e = r.Test(ctx, p, proof.Candidate)
	}
	if e == nil {
		proof.Result = "fixture_verified"
		fmt.Fprintf(w, "test     exit 0 (%d passed)\n", proof.QA.Passed)
	}
	if err := WriteJSON(filepath.Join(r.Dir, "receipt.json"), proof); err != nil {
		return proof, err
	}
	return proof, e
}
