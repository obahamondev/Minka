package console

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/base64"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/tracker"
)

// This registry is installed by the operator. The API accepts only an alias.
// Scope includes an individual actor, not every editor of a project.
type trackerGrant struct {
	Issue *tracker.GitHubIssueLimit `json:"github_issue,omitempty"`

	Workspace     string `json:"workspace"`
	Project       string `json:"project"`
	Actor         string `json:"actor"`
	Alias         string `json:"alias"`
	Provider      string `json:"provider"`
	Scope         string `json:"scope"`
	Resource      string `json:"resource_id"`
	Tenant        string `json:"tenant,omitempty"`
	Revision      int64  `json:"revision"`
	Read          string `json:"read_ref"`
	Create        string `json:"create_ref,omitempty"`
	Publisher     int64  `json:"publisher_id,omitempty"`
	Subject       string `json:"publisher_subject,omitempty"`
	IssueType     string `json:"issue_type_id,omitempty"`
	Board         string `json:"board_id,omitempty"`
	LinearProject string `json:"project_id,omitempty"`
	Repository    string `json:"repository,omitempty"`
	Branch        string `json:"branch,omitempty"`
	Base          string `json:"base_sha,omitempty"`
	Ready         string `json:"ready,omitempty"`
	ShowTitles    bool   `json:"show_titles,omitempty"`
}
type TrackerBindings struct {
	session   *sessionReader
	path      string
	grants    map[string]trackerGrant
	transport http.RoundTripper
}

func (g trackerGrant) binding() tracker.Binding {
	ready := g.Ready
	if ready == "" {
		ready = "factory:ready"
	}
	return tracker.Binding{ID: g.Alias, Project: g.Project, Provider: g.Provider, Scope: g.Scope, Tenant: g.Tenant, Ready: ready, PublisherID: g.Publisher}
}
func (g trackerGrant) target() tracker.Target {
	return tracker.Target{ResourceID: g.Resource, BoardID: g.Board, ProjectID: g.LinearProject, IssueTypeID: g.IssueType, PublisherSubject: g.Subject}
}
func (g trackerGrant) repository() string {
	if g.Provider == "github" {
		return g.Scope
	}
	return g.Repository
}
func (g trackerGrant) pin() string { return domain.Key("scope.v1", g) }
func (g trackerGrant) key() string { return domain.Key(g.Workspace, g.Project, g.Actor, g.Alias) }
func (g trackerGrant) reader() *tracker.GitHubReader {
	if g.Issue == nil {
		return nil
	}
	return &tracker.GitHubReader{GitHubIssueLimit: *g.Issue, Branch: g.Branch, Head: g.Base}
}
func (g trackerGrant) active(now int64) bool { return g.Issue == nil || g.Issue.Active(now) }
func (g trackerGrant) expires(at int64) int64 {
	if g.Issue != nil {
		return min(at, g.Issue.Until)
	}
	return at
}

func (g trackerGrant) valid() bool {
	if g.Issue != nil && (g.Provider != "github" || !g.Issue.Valid() || g.Create != "" || g.Branch == "" || g.Base == "") {
		return false
	}
	for _, id := range []string{g.Workspace, g.Project, g.Actor} {
		if !slug.MatchString(id) || len(id) != 26 {
			return false
		}
	}
	ref := func(v string) bool {
		return slug.MatchString(v) && strings.HasSuffix(v, ".ref") && !strings.Contains(v, "..")
	}
	if !slug.MatchString(g.Alias) || !domain.ID(g.Scope) || !slug.MatchString(g.Resource) || g.Revision < 1 || !ref(g.Read) {
		return false
	}
	if !g.target().ValidFor(g.binding()) || (g.Ready != "" && !domain.ID(g.Ready)) || (g.Repository != "" && (!repoName(g.Repository) || g.Repository != g.repository())) ||
		(g.Branch != "" || g.Base != "") && (g.repository() == "" || !branchName(g.Branch) || !domain.SHA(g.Base)) {
		return false
	}
	if g.Create != "" {
		if !ref(g.Create) || g.Create == g.Read || (g.Provider == "github" && g.Publisher <= 0) || (g.Provider != "github" && g.Subject == "") {
			return false
		}
	} else if g.Publisher != 0 || g.Subject != "" || g.IssueType != "" {
		return false
	}
	if _, err := (tracker.Client{Binding: g.binding()}).Source(); err != nil {
		return false
	}
	switch g.Provider {
	case "github":
		return g.Tenant == "" && repoName(g.Scope)
	case "jira":
		return g.Tenant != ""
	case "linear":
		return g.Tenant == "" && g.Resource == g.Scope
	}
	return false
}

// Check revocation without fetching credential bytes for a view request.
func (b *TrackerBindings) available(name string) bool {
	if name == sessionRef {
		if b.session == nil {
			return false
		}
		_, ok := b.sessionAccess(b.session.grant, false)
		return ok
	}
	return b.session == nil && b.metadataAvailable(name, 8192)
}

func (b *TrackerBindings) metadataAvailable(name string, max int64) bool {
	if !slug.MatchString(name) || !private(b.path, true) {
		return false
	}
	real, err := filepath.EvalSymlinks(b.path)
	if err != nil || real != b.path {
		return false
	}
	st, err := os.Lstat(filepath.Join(b.path, name))
	return err == nil && st.Mode().IsRegular() && st.Mode() == 0600 && st.Size() > 0 && st.Size() <= max &&
		st.Sys().(*syscall.Stat_t).Uid == uint32(os.Geteuid()) && st.Sys().(*syscall.Stat_t).Nlink == 1
}

func (b *TrackerBindings) file(name string, max int64) ([]byte, error) {
	if !b.metadataAvailable(name, max) {
		return nil, domain.ErrDenied
	}
	dir, err := os.OpenRoot(b.path)
	if err != nil {
		return nil, domain.ErrDenied
	}
	defer dir.Close()
	info, err := dir.Lstat(name)
	if err != nil || !info.Mode().IsRegular() {
		return nil, domain.ErrDenied
	}
	f, err := dir.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, domain.ErrDenied
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !os.SameFile(st, info) || !st.Mode().IsRegular() || st.Mode() != 0600 || st.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) || st.Sys().(*syscall.Stat_t).Nlink != 1 {
		return nil, domain.ErrDenied
	}
	raw, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil || len(raw) == 0 || int64(len(raw)) > max {
		clear(raw)
		return nil, domain.ErrDenied
	}
	return raw, nil
}

// OpenTrackerBindings loads metadata only. Credentials are separate files,
// resolved for a single authorized operation, never returned to clients.
func OpenTrackerBindings(dir string) (*TrackerBindings, error) {
	if dir == "" {
		return nil, nil
	}
	path, err := filepath.Abs(dir)
	if err != nil || path == "/" {
		return nil, domain.ErrInvalid
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil || real != path {
		return nil, domain.ErrDenied
	}
	b := &TrackerBindings{path: path, grants: map[string]trackerGrant{}}
	data, err := b.file("bindings.json", 256<<10)
	if err != nil {
		return nil, err
	}
	defer clear(data)
	var entries []trackerGrant
	if domain.Sensitive(data) || domain.Strict(data, &entries) != nil || len(entries) == 0 || len(entries) > 512 {
		return nil, domain.ErrInvalid
	}
	refs := map[string]bool{}
	destinations := map[string]string{}
	for _, g := range entries {
		// Different actors may hold different rights to one alias. One alias
		// cannot silently select another site, board or provider project.
		key := domain.Key(g.Workspace, g.Project, g.Alias)
		dest := domain.Key(g.Provider, g.Scope, g.Resource, g.Tenant, g.Board, g.LinearProject, g.Ready)
		if l := g.Issue; l != nil {
			dest = domain.Key(dest, l.OwnerID, l.ID, l.Number, g.Branch, g.Base)
		}
		if prior, ok := destinations[key]; ok && prior != dest {
			return nil, domain.ErrInvalid
		}
		destinations[key] = dest
		if _, ok := b.grants[g.key()]; ok || !g.valid() || refs[g.Read] || refs[g.Create] {
			return nil, domain.ErrInvalid
		}
		refs[g.Read] = true
		if g.Create != "" {
			refs[g.Create] = true
		}
		b.grants[g.key()] = g
	}
	return b, nil
}
func (q *request) grantFor(p Plan) (trackerGrant, bool) {
	return q.registeredGrant(p, q.who.User.ID)
}

// Look up the immutable registration for a named actor. Never resolve a
// credential or authorize a provider request on behalf of a reviewer.
func (q *request) registeredGrant(p Plan, actor string) (trackerGrant, bool) {
	b := q.c.bindings
	if b == nil {
		return trackerGrant{}, false
	}
	g, ok := b.grants[domain.Key(q.w, q.p, actor, p.Config.Binding)]
	return g, ok && g.Provider == p.Config.Tracker && g.Scope == p.Config.Scope &&
		(g.repository() == "" || g.repository() == p.Config.Repository) &&
		(g.Branch == "" || g.Branch == p.Config.Branch && g.Base == p.Config.Base)
}

type operationKeys struct {
	alias        string
	read, create []byte
	recheck      func(context.Context) error
}

func (k *operationKeys) Resolve(ctx context.Context, id, action string) ([]byte, error) {
	if ctx.Err() != nil || k.alias != id || k.recheck == nil || k.recheck(ctx) != nil {
		return nil, domain.ErrDenied
	}
	if action == "read" && len(k.read) > 0 {
		return bytes.Clone(k.read), nil
	}
	if action == "create" && len(k.create) > 0 {
		return bytes.Clone(k.create), nil
	}
	return nil, domain.ErrDenied
}
func (k *operationKeys) close() { clear(k.read); clear(k.create) }

func (b *TrackerBindings) keys(g trackerGrant, write bool) (*operationKeys, error) {
	k := &operationKeys{alias: g.Alias}
	fail := func() (*operationKeys, error) { k.close(); return nil, domain.ErrDenied }
	load := func(name string) []byte {
		data, err := b.file(name, 8192)
		if err != nil {
			return nil
		}
		data = bytes.TrimSuffix(data, []byte{'\n'})
		for _, c := range data {
			if c < 33 || c > 126 {
				clear(data)
				return nil
			}
		}
		return data
	}
	if g.Read == sessionRef || b.session != nil {
		if write || g.Read != sessionRef {
			return fail()
		}
		k.read, _ = b.sessionAccess(g, true)
	} else {
		k.read = load(g.Read)
	}
	if len(k.read) == 0 {
		return fail()
	}
	if g.Provider == "jira" && !jiraBasic(k.read) {
		return fail()
	}
	if write {
		if g.Create == "" || !g.valid() {
			return fail()
		}
		k.create = load(g.Create)
		if len(k.create) == 0 || bytes.Equal(k.create, k.read) || g.Provider == "jira" && !jiraBasic(k.create) {
			return fail()
		}
	}
	return k, nil
}

// A probe, sync or delivery may issue multiple HTTP requests. Recheck the
// actor and the operation fence before releasing credentials for each one.
// Never carry a rotated credential or a replacement grant into an old attempt.
// No transaction spans the network round trip.
func (q *request) trackerClient(ctx context.Context, p Plan, g trackerGrant, write bool, fence func() error) (tracker.Client, func(), error) {
	if fence == nil {
		return tracker.Client{}, nil, domain.ErrDenied
	}
	if e := q.scoped(ctx, p, g, fence); e != nil {
		return tracker.Client{}, nil, e
	}
	b := q.c.bindings
	k, e := b.keys(g, write)
	if e != nil {
		return tracker.Client{}, nil, e
	}
	k.recheck = func(ctx context.Context) error {
		if err := q.scoped(ctx, p, g, fence); err != nil {
			return err
		}
		current, err := b.keys(g, write)
		if err != nil {
			return err
		}
		defer current.close()
		if subtle.ConstantTimeCompare(current.read, k.read) != 1 || subtle.ConstantTimeCompare(current.create, k.create) != 1 {
			return domain.ErrDenied
		}
		return nil
	}
	c := tracker.Client{Binding: g.binding(), Target: g.target(), Credentials: k, Transport: b.transport, JiraBasic: g.Provider == "jira", GitHubOnly: g.reader(), Now: q.c.s.now}
	return c, k.close, nil
}

func jiraBasic(data []byte) bool {
	plain := make([]byte, base64.StdEncoding.DecodedLen(len(data)))
	defer clear(plain)
	n, err := base64.StdEncoding.Strict().Decode(plain, data)
	name, key, ok := bytes.Cut(plain[:n], []byte(":"))
	return err == nil && ok && len(name) > 0 && len(key) > 0 && !bytes.ContainsAny(plain[:n], "\x00\r\n")
}

// Return selectable destinations, never operator filenames or other actors.
func trackerOptions(q *request) (any, error) {
	options := []object{}
	if b := q.c.bindings; b != nil {
		for _, g := range b.grants {
			if g.Workspace != q.w || g.Project != q.p || g.Actor != q.who.User.ID {
				continue
			}
			setup, err := b.Inspect(q.w, q.p, q.who.User.ID, g.Alias)
			if err != nil {
				return nil, err
			}

			out := object{"setup": setup, "alias": g.Alias, "provider": g.Provider, "scope": g.Scope, "resource_id": g.Resource, "create_configured": g.Create != "", "show_titles": g.ShowTitles}
			for k, v := range map[string]string{"tenant": g.Tenant, "repository": g.repository(), "branch": g.Branch, "base_sha": g.Base, "board_id": g.Board, "project_id": g.LinearProject, "issue_type_id": g.IssueType} {
				if v != "" {
					out[k] = v
				}
			}
			options = append(options, out)
		}
	}
	sort.Slice(options, func(i, j int) bool { return options[i]["alias"].(string) < options[j]["alias"].(string) })
	return object{"bindings": options}, nil
}

func (b *TrackerBindings) allowsIssueRequests() bool {
	if b != nil {
		for _, g := range b.grants {
			if g.Create != "" {
				return true
			}
		}
	}
	return false
}
