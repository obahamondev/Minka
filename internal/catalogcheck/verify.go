// Package catalogcheck verifies the checked-in CAT-18 contract on public
// GitHub. It never accepts a user-supplied receipt, API host or credential.
package catalogcheck

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
)

const (
	repo          = "obahamondev/Minka"
	api           = "https://api.github.com/repos/" + repo
	raw           = "https://raw.githubusercontent.com/" + repo + "/"
	workflow      = ".github/workflows/cat18.yml"
	prefix        = "pilots/CAT-18/"
	fileLimit     = 524288
	responseLimit = 2 << 20
)

var branch = regexp.MustCompile(`^experimental/cat-18-[A-Za-z0-9][A-Za-z0-9._-]{0,79}$`)

var names = [...]string{
	"go.mod",
	"vercel.json",
	"main.go",
	"internal/cataloghost/host.go",
	"internal/catalogkit/service.go",
	"supabase/migrations/20261229063118_catalog_items.sql",
	"supabase/migrations/20261229063137_catalog_storage.sql",
	"catalog.go",
	"public/index.html",
	"public/app.js",
	"public/theme.css",
}

var pinned = map[string]string{
	"ci/cat18-check.sh":                  "sha256:908ca2bfb17f1df153feec2b9241a80ff20790f3ebd0ae2253aa7c7c127f8901",
	"ci/testdata/cat18/catalog_test.go":  "sha256:3b11fe3dc34d7ff2e38db28a0396ac402867c186ecaea30bcfe3d12356f030a2",
	"ci/testdata/containment/Dockerfile": "sha256:beb5511cc6fb49b723f249aaffec7ec7ab8e1c6f379a0eae37e7b683e8542fb0",
	workflow:                             "sha256:fd6cc68dec09d1dd91c5b4366c644132248a5caf7fd05926e02183fe3d918117",
}

// ContractDigest is part of the review pin. Changing the independent runner,
// test, Dockerfile, workflow or input set invalidates the prior contract.
func ContractDigest() string {
	return domain.Key("catalogcheck.contract.v1", repo, workflow, branch.String(), prefix, names, fileLimit, pinned)
}

type Evidence struct {
	SHA             string
	Run             int64
	Attempt         int
	BuildJob, QAJob int64
	Proof           string
	Completed       time.Time
}

func valid(base, sha string, run int64, attempt int, files map[string]string) bool {
	if !domain.SHA(base) || !domain.SHA(sha) || base == sha || run < 1 || attempt < 1 || len(files) != len(names) {
		return false
	}
	for _, name := range names {
		if !domain.Digest(files[name]) {
			return false
		}
	}
	return true
}

func (e Evidence) digest(base string, files map[string]string) string {
	e.Proof = ""
	return domain.Key("catalogcheck.observation.v1", ContractDigest(), base, files, e)
}

// Matches checks the integrity of a previously verified local observation.
// Only Verify can establish the current public Actions result.
func (e Evidence) Matches(base string, files map[string]string) bool {
	return valid(base, e.SHA, e.Run, e.Attempt, files) && e.BuildJob > 0 && e.QAJob > 0 && e.BuildJob != e.QAJob && !e.Completed.IsZero() && e.Proof == e.digest(base, files)
}

type repository struct {
	FullName string `json:"full_name"`
	Private  *bool
}

func (r repository) public() bool { return r.FullName == repo && r.Private != nil && !*r.Private }

type runInfo struct {
	ID                              int64
	Attempt                         int    `json:"run_attempt"`
	HeadSHA                         string `json:"head_sha"`
	Branch                          string `json:"head_branch"`
	Path, Event, Status, Conclusion string
	Repository                      repository
	HeadRepository                  repository `json:"head_repository"`
}
type step struct{ Name, Status, Conclusion string }
type job struct {
	ID                       int64
	Run                      int64  `json:"run_id"`
	Attempt                  int    `json:"run_attempt"`
	HeadSHA                  string `json:"head_sha"`
	Name, Status, Conclusion string
	Labels                   []string
	Completed                time.Time `json:"completed_at"`
	Steps                    []step
}
type jobs struct {
	Total int `json:"total_count"`
	Jobs  []job
}
type ref struct{ SHA string }
type change struct{ Filename, Status, SHA string }
type commit struct {
	SHA     string
	Parents []ref
	Files   []change
	Commit  struct{ Tree ref }
}
type entry struct {
	Path, Type, Mode, SHA string
	Size                  int
}
type tree struct {
	SHA       string
	Truncated *bool
	Tree      []entry
}

func (r runInfo) check(sha string, id int64, attempt int) error {
	if r.ID != id || r.Attempt != attempt || r.HeadSHA != sha || r.Event != "push" || r.Path != workflow ||
		!branch.MatchString(r.Branch) || !r.Repository.public() || !r.HeadRepository.public() {
		return domain.ErrDenied
	}
	if r.Status != "completed" {
		return domain.ErrWait
	}
	if r.Conclusion != "success" {
		return domain.ErrDenied
	}
	return nil
}

func (j job) verified(kind string, e Evidence) bool {
	if j.ID <= 0 || j.Run != e.Run || j.Attempt != e.Attempt || j.HeadSHA != e.SHA || j.Status != "completed" || j.Conclusion != "success" ||
		j.Completed.IsZero() || len(j.Labels) != 1 || j.Labels[0] != "ubuntu-24.04" {
		return false
	}
	bound, done := false, false
	for _, s := range j.Steps {
		if s.Status != "completed" || s.Conclusion != "success" {
			return false
		}
		switch {
		case s.Name == "Bind reviewed candidate":
			if bound {
				return false
			}
			bound = true
		case strings.HasPrefix(s.Name, "Isolated "):
			if !bound || done || s.Name != "Isolated "+kind {
				return false
			}
			done = true
		}
	}
	return bound && done
}

func (list jobs) evidence(r runInfo) (Evidence, error) {
	e := Evidence{SHA: r.HeadSHA, Run: r.ID, Attempt: r.Attempt}
	if list.Total != 2 || len(list.Jobs) != 2 {
		return Evidence{}, domain.ErrDenied
	}
	for _, j := range list.Jobs {
		switch j.Name {
		case "CAT-18 build":
			e.BuildJob = j.ID
		case "CAT-18 qa":
			e.QAJob = j.ID
		default:
			return Evidence{}, domain.ErrDenied
		}
		if !j.verified(strings.TrimPrefix(j.Name, "CAT-18 "), e) {
			return Evidence{}, domain.ErrDenied
		}
		if j.Completed.After(e.Completed) {
			e.Completed = j.Completed.UTC()
		}
	}
	if e.BuildJob == 0 || e.QAJob == 0 || e.BuildJob == e.QAJob {
		return Evidence{}, domain.ErrDenied
	}
	return e, nil
}

// Inspect the commit diff and tree independently. The commits API alone
// omits mode bits, and a single added path could otherwise be a symlink.
func (c commit) check(base, sha string, files map[string]string) (map[string]string, error) {
	if c.SHA != sha || len(c.Parents) != 1 || c.Parents[0].SHA != base || !domain.SHA(c.Commit.Tree.SHA) || len(c.Files) != len(names) {
		return nil, domain.ErrDenied
	}
	blobs := map[string]string{}
	for _, v := range c.Files {
		path, ok := strings.CutPrefix(v.Filename, prefix)
		if !ok || files[path] == "" || blobs[path] != "" || v.Status != "added" || !domain.SHA(v.SHA) {
			return nil, domain.ErrDenied
		}
		blobs[path] = v.SHA
	}
	return blobs, nil
}
func (t tree) check(root string, blobs map[string]string) bool {
	if t.SHA != root || t.Truncated == nil || *t.Truncated {
		return false
	}
	seen := map[string]bool{}
	for _, v := range t.Tree {
		path, ok := strings.CutPrefix(v.Path, prefix)
		if !ok {
			continue
		}
		if v.Type == "tree" && v.Mode == "040000" {
			continue
		}
		if v.Type != "blob" || v.Mode != "100644" || v.Size <= 0 || v.Size > fileLimit || seen[path] || blobs[path] == "" || blobs[path] != v.SHA {
			return false
		}
		seen[path] = true
	}
	return len(seen) == len(names)
}

type fetch func(string) ([]byte, error)

// Verify resolves one push attempt on the public repository and compares
// every reviewed source and CI input at the exact candidate commit.
func Verify(ctx context.Context, base, sha string, run int64, attempt int, files map[string]string) (Evidence, error) {
	if !valid(base, sha, run, attempt, files) {
		return Evidence{}, domain.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	client := &http.Client{Transport: &http.Transport{Proxy: nil, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}, MaxResponseHeaderBytes: 64 << 10},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	get := func(address string) ([]byte, error) {
		req, e := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
		if e != nil {
			return nil, domain.ErrInvalid
		}
		req.Header.Set("User-Agent", "Minka-CAT-18-checks")
		resp, e := client.Do(req)
		if e != nil {
			return nil, domain.ErrWait
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, domain.ErrWait
		}
		b, e := io.ReadAll(io.LimitReader(resp.Body, responseLimit+1))
		if e != nil {
			return nil, domain.ErrWait
		}
		if len(b) > responseLimit {
			return nil, domain.ErrCorrupt
		}
		return b, nil
	}
	return verify(get, base, sha, run, attempt, files)
}

func verify(get fetch, base, sha string, id int64, attempt int, files map[string]string) (Evidence, error) {
	var empty Evidence
	if !valid(base, sha, id, attempt, files) {
		return empty, domain.ErrInvalid
	}
	decode := func(path string, v any) error {
		b, e := get(api + path)
		if e != nil {
			return e
		}
		if json.Unmarshal(b, v) != nil {
			return domain.ErrCorrupt
		}
		return nil
	}
	path := fmt.Sprintf("/actions/runs/%d/attempts/%d", id, attempt)
	var r runInfo
	if e := decode(path, &r); e != nil {
		return empty, e
	}
	if e := r.check(sha, id, attempt); e != nil {
		return empty, e
	}
	var list jobs
	if e := decode(path+"/jobs?per_page=10", &list); e != nil {
		return empty, e
	}
	out, e := list.evidence(r)
	if e != nil {
		return empty, e
	}
	var head commit
	if e = decode("/commits/"+sha, &head); e != nil {
		return empty, e
	}
	blobs, e := head.check(base, sha, files)
	if e != nil {
		return empty, e
	}
	var tree tree
	root := head.Commit.Tree.SHA
	if e = decode("/git/trees/"+root+"?recursive=1", &tree); e != nil {
		return empty, e
	}
	if !tree.check(root, blobs) {
		return empty, domain.ErrDenied
	}
	check := func(path, want string) error {
		data, e := get(raw + sha + "/" + path)
		if e != nil {
			return e
		}
		if len(data) == 0 || len(data) > fileLimit || domain.Hash(data) != want {
			return domain.ErrCorrupt
		}
		return nil
	}
	for path, want := range pinned {
		if e = check(path, want); e != nil {
			return empty, e
		}
	}
	for _, name := range names {
		if e = check(prefix+name, files[name]); e != nil {
			return empty, e
		}
	}
	out.Proof = out.digest(base, files)
	return out, nil
}
