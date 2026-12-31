package tracker

import (
	"context"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/store"
	"net/url"
	"slices"
	"strconv"
	"time"
)

// MergeProof is a read-only observation of an independently performed merge.
// Only squash or two-parent merges preserving the complete reviewed tree qualify.
type MergeProof struct {
	Head, Base, Final, Tree, Gate, Subject string
	Merged                                 int64
}

func (c Client) ProtectedTip(ctx context.Context, branch, sha string) error {
	if c.Binding.Provider != "github" || !domain.ID(branch) || !domain.SHA(sha) {
		return Denied
	}
	var reply struct {
		Name      string
		Protected bool
		Commit    struct{ SHA string }
	}
	if e := c.call(ctx, "GET", "/branches/"+url.PathEscape(branch), nil, &reply, false); e != nil {
		return e
	}
	if reply.Name != branch || !reply.Protected || reply.Commit.SHA != sha {
		return domain.ErrStale
	}
	return nil
}
func (c Client) Merged(ctx context.Context, n int, spec string, prior PullEvidence, p ReviewPolicy, gate store.Window) (MergeProof, error) {
	var none MergeProof
	now := c.now().Unix()
	if c.Binding.Provider != "github" || c.Binding.AllowComments || !domain.ID(p.Base) || n <= 0 || !domain.SHA(prior.Head) || !domain.SHA(prior.Base) || prior.Head == prior.Base || !domain.Digest(prior.ReviewDigest) || !domain.Digest(spec) || len(p.Mergers) == 0 || !domain.Digest(gate.Subject) || gate.Issued < 1 || gate.Issued > now || gate.Expires <= now || gate.Expires-gate.Issued > 900 {
		return none, Denied
	}
	original := prior
	original.Subject = ""
	if domain.Key(c.Binding.Scope, n, p, spec, original) != prior.Subject {
		return none, domain.ErrStale
	}
	path := "/pulls/" + strconv.Itoa(n)
	type ref struct {
		Ref, SHA string
		Repo     struct {
			Full string `json:"full_name"`
		}
	}
	type snapshot struct {
		Head, Base    ref
		User          struct{ ID int64 }
		State         string
		Draft, Merged bool
		Merger        struct{ ID int64 } `json:"merged_by"`
		Final         string             `json:"merge_commit_sha"`
		At            time.Time          `json:"merged_at"`
	}
	read := func() (snapshot, error) {
		var pr snapshot
		if e := c.call(ctx, "GET", path, nil, &pr, false); e != nil {
			return pr, e
		}
		if pr.Head.SHA != prior.Head || pr.Base.Ref != p.Base || pr.Head.Repo.Full != c.Binding.Scope || pr.Base.Repo.Full != c.Binding.Scope || pr.User.ID <= 0 || pr.Draft {
			return pr, domain.ErrStale
		}
		if pr.State == "open" && !pr.Merged && pr.Base.SHA == prior.Base {
			return pr, domain.ErrWait
		}
		if pr.State != "closed" || !pr.Merged || !domain.SHA(pr.Final) || pr.Final == prior.Head || pr.Final == prior.Base || pr.Base.SHA != prior.Base && pr.Base.SHA != pr.Final || pr.Merger.ID <= 0 || pr.Merger.ID == pr.User.ID || !slices.Contains(p.Mergers, pr.Merger.ID) || pr.At.Unix() <= gate.Issued || pr.At.Unix() >= gate.Expires || pr.At.Unix() > c.now().Unix() {
			return pr, domain.ErrStale
		}
		return pr, nil
	}
	pr, e := read()
	if e != nil {
		return none, e
	}
	checks, review, e := c.reviewChecks(ctx, path, pr.User.ID, prior.Head, p)
	if e != nil {
		return none, e
	}
	if review != prior.ReviewDigest || domain.Key(checks) != domain.Key(prior.Checks) {
		return none, domain.ErrStale
	}
	for _, check := range checks {
		if check.At > gate.Issued {
			return none, domain.ErrStale
		}
	}
	type commit struct {
		SHA     string
		Tree    struct{ SHA string }
		Parents []struct{ SHA string }
	}
	lookup := func(id string) (commit, error) {
		var v commit
		if e := c.call(ctx, "GET", "/git/commits/"+id, nil, &v, false); e != nil {
			return v, e
		}
		if v.SHA != id || !domain.SHA(v.Tree.SHA) {
			return v, domain.ErrStale
		}
		return v, nil
	}
	head, e := lookup(prior.Head)
	if e != nil {
		return none, e
	}
	final, e := lookup(pr.Final)
	if e != nil {
		return none, e
	}
	if head.Tree != final.Tree || len(final.Parents) < 1 || len(final.Parents) > 2 || final.Parents[0].SHA != prior.Base || len(final.Parents) == 2 && final.Parents[1].SHA != prior.Head {
		return none, domain.ErrStale
	}
	latest, e := read()
	if e != nil {
		return none, e
	}
	if latest != pr {
		return none, domain.ErrStale
	}
	if e = c.ProtectedTip(ctx, p.Base, pr.Final); e != nil {
		return none, e
	}
	if c.now().Unix() >= gate.Expires {
		return none, domain.ErrStale
	}
	return MergeProof{Head: prior.Head, Base: prior.Base, Final: pr.Final, Tree: final.Tree.SHA, Gate: gate.Subject, Merged: pr.At.Unix(), Subject: domain.Key("merge.v1", c.Binding.Scope, n, gate, prior.Subject, pr.Final, final.Tree.SHA, pr.At, pr.Merger.ID)}, nil
}
