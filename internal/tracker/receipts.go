package tracker

import (
	"context"
	"strconv"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/store"
)

func message(p Patch, key string) (string, error) {
	if !domain.Digest(key) || !domain.Digest(p.Run) {
		return "", Denied
	}
	switch p.State {
	case "waiting", "blocked", "staging_verified", "prod_verified", "rolled_back", "incident", "canceled", "report_delivered":
	default:
		return "", Denied
	}
	return "Minka · " + p.State + " · " + p.Run + " · operation " + key, nil
}

type githubComment struct {
	ID      int64
	Body    string
	URL     string    `json:"issue_url"`
	Created time.Time `json:"created_at"`
	Updated time.Time `json:"updated_at"`
	User    struct{ ID int64 }
}

func (c Client) validComment(i domain.Item, text string, v githubComment) bool {
	base, e := c.base()
	return e == nil && v.ID > 0 && v.Body == text && c.Binding.PublisherID > 0 && v.User.ID == c.Binding.PublisherID && v.URL == base+"/issues/"+i.External && !v.Created.IsZero() && v.Updated.Equal(v.Created)
}

// InspectUpdate requires exactly one unedited comment from the configured
// publisher. Anyone can echo the operation key in an issue comment.
func (c Client) InspectUpdate(ctx context.Context, i domain.Item, p Patch, key string) (string, error) {
	if c.Binding.Provider != "github" {
		return "", Unsupported
	}
	if !c.Binding.AllowComments || c.Binding.PublisherID <= 0 || !c.scoped(i) || !number.MatchString(i.External) || !number.MatchString(i.Native) {
		return "", Denied
	}
	text, e := message(p, key)
	if e != nil {
		return "", e
	}
	// Confirm that the external issue number still resolves to the same ID.
	if _, e = c.Fetch(ctx, i); e != nil {
		return "", e
	}
	found := ""
	for page := 1; page <= 5; page++ {
		var items []githubComment
		path := "/issues/" + i.External + "/comments?per_page=100&page=" + strconv.Itoa(page)
		if e = c.call(ctx, "GET", path, nil, &items, false); e != nil {
			return "", e
		}
		if len(items) > 100 || items == nil {
			return "", Malformed
		}
		for _, v := range items {
			if !c.validComment(i, text, v) {
				continue
			}
			if found != "" {
				return "", domain.ErrConflict
			}
			found = strconv.FormatInt(v.ID, 10)
		}
		if len(items) < 100 {
			if found == "" {
				return "", domain.ErrWait
			}
			return found, nil
		}
	}
	return "", domain.ErrWait
}

func (s Intake) canSync(binding string) error {
	if s.State == nil || s.Adapter == nil || !domain.ID(binding) || s.Profile.Target == "inbox" || s.Workflow.Mode != "preview" && s.Workflow.Mode != "production" {
		return Denied
	}
	if src, ok := s.Adapter.(boundSource); ok {
		b, e := src.Source()
		if e != nil || b.ID != binding || b.Project != s.Profile.Project || !b.AllowComments || b.Provider == "github" && b.PublisherID <= 0 {
			return Denied
		}
	}
	return nil
}

// ReconcileUpdate never writes to the tracker. Old effects may be accounted
// for after cancellation, but cannot close a newer run.
func (s Intake) ReconcileUpdate(ctx context.Context, binding, key string) error {
	if e := s.canSync(binding); e != nil {
		return e
	}
	inspect, ok := s.Adapter.(interface {
		InspectUpdate(context.Context, domain.Item, Patch, string) (string, error)
	})
	if !ok {
		return Unsupported
	}
	n, e := s.State.PendingNotice(ctx, store.TrackerTarget(binding), key)
	if e != nil {
		return e
	}
	r, e := s.State.Load(ctx, n.Run)
	if e != nil {
		return e
	}
	if r.Profile != s.Profile || r.Item.Binding != binding || r.Item.Project != s.Profile.Project {
		return Denied
	}
	ref, e := inspect.InspectUpdate(ctx, r.Item, Patch{State: n.Event.State, Run: r.ID}, n.Key)
	if e != nil {
		return e
	}
	return s.State.ConfirmNotice(ctx, n, ref)
}
