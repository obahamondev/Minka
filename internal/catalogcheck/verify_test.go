package catalogcheck

import (
	"encoding/json"
	"maps"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
)

func trusted(t *testing.T, path string) []byte {
	t.Helper()
	b, e := os.ReadFile("../../" + path)
	if e != nil || domain.Hash(b) != pinned[path] {
		t.Fatalf("review required for %s", path)
	}
	return b
}

func TestContractPins(t *testing.T) {
	w := string(trusted(t, workflow))
	shell := string(trusted(t, "ci/cat18-check.sh"))
	if !domain.Digest(ContractDigest()) || len(names) != 11 || len(pinned) != 4 {
		t.Fatal("incomplete contract")
	}
	for path, digest := range pinned {
		trusted(t, path)
		if path != workflow && !strings.Contains(w, strings.TrimPrefix(digest, "sha256:")+"  "+path) {
			t.Fatal("runner pin mismatch", path)
		}
	}
	if !strings.Contains(shell, "files=(\n  "+strings.Join(names[:], "\n  ")+"\n)") || !strings.Contains(shell, branch.String()) {
		t.Fatal("runner path set differs from verifier")
	}
}

// Only inert byte strings and simulated public metadata are used. No candidate
// is compiled and no token, network service, runner or Docker daemon is needed.
type fixture struct {
	base, sha string
	run       runInfo
	commit    commit
	tree      tree
	jobs      jobs
	files     map[string]string
	payload   map[string][]byte
}

func example(t *testing.T) fixture {
	t.Helper()
	f := fixture{base: strings.Repeat("a", 40), sha: strings.Repeat("b", 40), files: map[string]string{}, payload: map[string][]byte{}}
	if e := json.Unmarshal([]byte(`{
        "id":123,"run_attempt":2,"head_sha":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
        "head_branch":"experimental/cat-18-test","path":".github/workflows/cat18.yml","event":"push",
        "status":"completed","conclusion":"success","repository":{"full_name":"obahamondev/Minka","private":false},
        "head_repository":{"full_name":"obahamondev/Minka","private":false}}`), &f.run); e != nil {
		t.Fatal(e)
	}
	f.commit.SHA = f.sha
	f.commit.Parents = []ref{{f.base}}
	f.tree.SHA = strings.Repeat("c", 40)
	f.tree.Truncated = new(bool)
	f.commit.Commit.Tree.SHA = f.tree.SHA
	for _, path := range names {
		b := []byte("test bytes for " + path)
		f.files[path] = domain.Hash(b)
		sha := f.files[path][7:47]
		f.commit.Files = append(f.commit.Files, change{prefix + path, "added", sha})
		f.tree.Tree = append(f.tree.Tree, entry{prefix + path, "blob", "100644", sha, len(b)})
		f.payload[prefix+path] = b
	}
	for path := range pinned {
		f.payload[path] = trusted(t, path)
	}
	f.jobs.Total = 2
	for i, kind := range []string{"build", "qa"} {
		j := job{ID: int64(21 + i), Run: 123, Attempt: 2, Labels: []string{"ubuntu-24.04"}, Name: "CAT-18 " + kind,
			HeadSHA: f.sha, Status: "completed", Conclusion: "success", Completed: time.Unix(1700000000+int64(i), 0).UTC(),
			Steps: []step{{"Bind reviewed candidate", "completed", "success"}, {"Isolated " + kind, "completed", "success"}}}
		f.jobs.Jobs = append(f.jobs.Jobs, j)
	}
	return f
}
func (f fixture) verify(t *testing.T) (Evidence, error) {
	t.Helper()
	calls := map[string]bool{}
	get := func(path string) ([]byte, error) {
		if calls[path] {
			t.Fatal("duplicate public read")
		}
		calls[path] = true
		switch path {
		case api + "/actions/runs/123/attempts/2":
			return json.Marshal(f.run)
		case api + "/actions/runs/123/attempts/2/jobs?per_page=10":
			return json.Marshal(f.jobs)
		case api + "/commits/" + f.sha:
			return json.Marshal(f.commit)
		case api + "/git/trees/" + f.commit.Commit.Tree.SHA + "?recursive=1":
			return json.Marshal(f.tree)
		}
		rel, ok := strings.CutPrefix(path, raw+f.sha+"/")
		if !ok || f.payload[rel] == nil {
			t.Fatal("unexpected endpoint")
		}
		return f.payload[rel], nil
	}
	proof, e := verify(get, f.base, f.sha, 123, 2, f.files)
	if e == nil && len(calls) != 4+len(names)+len(pinned) {
		t.Fatal("incomplete verification")
	}
	return proof, e
}

func TestVerifiedPair(t *testing.T) {
	f := example(t)
	e, err := f.verify(t)
	if err != nil || e.Run != 123 || e.Attempt != 2 || e.SHA != f.sha || !e.Completed.Equal(f.jobs.Jobs[1].Completed) ||
		e.BuildJob != 21 || e.QAJob != 22 || !e.Matches(f.base, f.files) {
		t.Fatal("incomplete pair", err)
	}
	changed := maps.Clone(f.files)
	changed["catalog.go"] = domain.Key("different")
	if e.Matches(f.base, changed) || e.Matches(f.sha, f.files) {
		t.Fatal("wrong source accepted")
	}
	e.Attempt++
	if e.Matches(f.base, f.files) {
		t.Fatal("attempt not pinned")
	}
}

func TestRejectForeignOrPartialChecks(t *testing.T) {
	for name, mutate := range map[string]func(*fixture){
		"base":                  func(f *fixture) { f.base = f.sha },
		"missing source":        func(f *fixture) { delete(f.files, "catalog.go") },
		"unreviewed source":     func(f *fixture) { f.files["../extra"] = domain.Key("bad") },
		"different SHA":         func(f *fixture) { f.run.HeadSHA = f.base },
		"private":               func(f *fixture) { f.run.Repository.Private = nil },
		"fork":                  func(f *fixture) { f.run.HeadRepository.FullName = "other/project" },
		"nonpush":               func(f *fixture) { f.run.Event = "pull_request" },
		"wrong workflow":        func(f *fixture) { f.run.Path = "another.yml" },
		"wrong branch":          func(f *fixture) { f.run.Branch = "main" },
		"different attempt":     func(f *fixture) { f.run.Attempt = 1 },
		"different parent":      func(f *fixture) { f.commit.Parents[0].SHA = f.sha },
		"merge":                 func(f *fixture) { f.commit.Parents = append(f.commit.Parents, ref{f.sha}) },
		"modified":              func(f *fixture) { f.commit.Files[0].Status = "modified" },
		"unapproved path":       func(f *fixture) { f.commit.Files[0].Filename = "go.mod" },
		"duplicate path":        func(f *fixture) { f.commit.Files[1] = f.commit.Files[0] },
		"truncated":             func(f *fixture) { *f.tree.Truncated = true },
		"symlink":               func(f *fixture) { f.tree.Tree[0].Mode = "120000" },
		"tree mismatch":         func(f *fixture) { f.tree.Tree[0].SHA = f.base },
		"extra file":            func(f *fixture) { f.tree.Tree = append(f.tree.Tree, entry{Path: prefix + "extra"}) },
		"candidate mismatch":    func(f *fixture) { f.payload[prefix+"catalog.go"] = []byte("different code") },
		"test rewrite":          func(f *fixture) { f.payload["ci/testdata/cat18/catalog_test.go"] = []byte("other test") },
		"different job SHA":     func(f *fixture) { f.jobs.Jobs[0].HeadSHA = f.base },
		"different job attempt": func(f *fixture) { f.jobs.Jobs[1].Attempt = 1 },
		"same job":              func(f *fixture) { f.jobs.Jobs[1].ID = f.jobs.Jobs[0].ID },
		"missing job":           func(f *fixture) { f.jobs.Jobs = f.jobs.Jobs[:1] },
		"runner":                func(f *fixture) { f.jobs.Jobs[1].Labels = []string{"self-hosted"} },
		"wrong stage":           func(f *fixture) { f.jobs.Jobs[1].Steps[1].Name = "Isolated build" },
		"skipped":               func(f *fixture) { f.jobs.Jobs[1].Steps[1].Conclusion = "skipped" },
		"unbound":               func(f *fixture) { f.jobs.Jobs[0].Steps = f.jobs.Jobs[0].Steps[1:] },
	} {
		t.Run(name, func(t *testing.T) {
			f := example(t)
			mutate(&f)
			if proof, e := f.verify(t); e == nil || proof != (Evidence{}) {
				t.Fatal("unexpected receipt")
			}
		})
	}
	f := example(t)
	f.run.Status = "in_progress"
	if _, e := f.verify(t); e != domain.ErrWait {
		t.Fatal("pending verification should wait")
	}
}
