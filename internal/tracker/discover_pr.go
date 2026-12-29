package tracker

import (
	"context"
	"errors"

	"github.com/obahamondev/Minka/internal/domain"
)

// FindPull reads candidates associated with the exact commit. It neither
// creates a pull request nor treats author text as a trusted issue link.
func (c Client) FindPull(ctx context.Context, head, base, branch string) (int, error) {
	if c.Binding.Provider != "github" || c.Binding.AllowComments || !domain.SHA(head) || !domain.SHA(base) || head == base || !domain.ID(branch) {
		return 0, Denied
	}
	type ref struct {
		Ref, SHA string
		Repo     struct {
			Full string `json:"full_name"`
		}
	}
	var list []struct {
		Number        int
		Draft, Merged bool
		State         string
		Head, Base    ref
	}
	e := c.call(ctx, "GET", "/commits/"+head+"/pulls?per_page=100", nil, &list, false)
	if errors.Is(e, NotFound) {
		return 0, domain.ErrWait
	}
	if e != nil {
		return 0, e
	}
	if list == nil || len(list) >= 100 {
		return 0, domain.ErrWait
	}
	pull := 0
	for _, v := range list {
		if v.State != "open" || v.Draft || v.Merged || v.Head.SHA != head || v.Base.Ref != branch {
			continue
		}
		if v.Number < 1 || v.Base.Repo.Full != c.Binding.Scope || v.Head.Repo.Full != c.Binding.Scope {
			return 0, Denied
		}
		if v.Base.SHA != base {
			return 0, domain.ErrStale
		}
		if pull != 0 {
			return 0, domain.ErrConflict
		}
		pull = v.Number
	}
	if pull == 0 {
		return 0, domain.ErrWait
	}
	return pull, nil
}
