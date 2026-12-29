package console

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/tracker"
)

// This registry is installed by the operator. The API accepts only an alias.
// Scope includes an individual actor, not every editor of a project.
type trackerGrant struct {
	Workspace string `json:"workspace"`
	Project   string `json:"project"`
	Actor     string `json:"actor"`
	Alias     string `json:"alias"`
	Provider  string `json:"provider"`
	Scope     string `json:"scope"`
	Resource  string `json:"resource_id"`
	Tenant    string `json:"tenant,omitempty"`
	Revision  int64  `json:"revision"`
	Read      string `json:"read_ref"`
	Create    string `json:"create_ref,omitempty"`
	Publisher int64  `json:"publisher_id,omitempty"`
}
type TrackerBindings struct {
	path      string
	grants    map[string]trackerGrant
	transport http.RoundTripper
}

func (g trackerGrant) binding() tracker.Binding {
	return tracker.Binding{ID: g.Alias, Project: g.Project, Provider: g.Provider, Scope: g.Scope, Tenant: g.Tenant, Ready: "factory:ready", PublisherID: g.Publisher}
}
func (g trackerGrant) pin() string { return domain.Key("scope.v1", g) }
func (g trackerGrant) key() string { return domain.Key(g.Workspace, g.Project, g.Actor, g.Alias) }
func (g trackerGrant) valid() bool {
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
	if g.Create != "" {
		if g.Provider != "github" || !ref(g.Create) || g.Create == g.Read || g.Publisher <= 0 {
			return false
		}
	} else if g.Publisher != 0 {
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

func (b *TrackerBindings) file(name string, max int64) ([]byte, error) {
	if !slug.MatchString(name) || !private(b.path, true) {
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
	if err != nil || !os.SameFile(st, info) || !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 || st.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) || st.Sys().(*syscall.Stat_t).Nlink != 1 {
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
	for _, g := range entries {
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
	b := q.c.bindings
	if b == nil {
		return trackerGrant{}, false
	}
	g, ok := b.grants[domain.Key(q.w, q.p, q.who.User.ID, p.Config.Binding)]
	return g, ok && g.Provider == p.Config.Tracker && g.Scope == p.Config.Scope && (g.Provider != "github" || g.Scope == p.Config.Repository)
}

type operationKeys struct {
	alias        string
	read, create []byte
}

func (k *operationKeys) Resolve(ctx context.Context, id, action string) ([]byte, error) {
	if ctx.Err() != nil || k.alias != id {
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

func (b *TrackerBindings) client(g trackerGrant, write bool) (tracker.Client, func(), error) {
	k := &operationKeys{alias: g.Alias}
	fail := func() (tracker.Client, func(), error) { k.close(); return tracker.Client{}, nil, domain.ErrDenied }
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
	k.read = load(g.Read)
	if len(k.read) == 0 {
		return fail()
	}
	if g.Provider == "jira" {
		plain := make([]byte, base64.StdEncoding.DecodedLen(len(k.read)))
		defer clear(plain)
		n, err := base64.StdEncoding.Decode(plain, k.read)
		name, key, valid := bytes.Cut(plain[:n], []byte(":"))
		if err != nil || !valid || len(name) == 0 || len(key) == 0 {
			return fail()
		}
	}
	if write {
		if g.Create == "" || g.Provider != "github" {
			return fail()
		}
		k.create = load(g.Create)
		if len(k.create) == 0 || bytes.Equal(k.create, k.read) {
			return fail()
		}
	}
	c := tracker.Client{Binding: g.binding(), Credentials: k, Transport: b.transport, JiraBasic: g.Provider == "jira"}
	return c, k.close, nil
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
