package tracker

import (
	"context"
	"errors"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/store"
	"github.com/obahamondev/Minka/internal/workflow"
	"io"
	"net/http"
)

type Intake struct {
	Adapter  Adapter
	State    *store.DB
	Workflow workflow.Workflow
	Profile  store.Profile
}

func (s Intake) accept(ctx context.Context, e Event) (store.Admission, error) {
	if e.Item.Project != s.Profile.Project {
		return store.Admission{}, Denied
	}
	return s.State.Admit(ctx, e.Item, e.Delivery, s.Workflow, s.Profile)
}

// Poll reads exactly one page. The caller persists the returned cursor only
// after every item commits. Restarting a page is safe.
func (s Intake) Poll(ctx context.Context, cursor string) (string, int, error) {
	page, e := s.Adapter.Discover(ctx, cursor)
	if e != nil {
		return cursor, 0, e
	}
	accepted := 0
	for _, i := range page.Items {
		a, e := s.accept(ctx, Event{"poll:" + domain.Key(i), i})
		if e != nil {
			return cursor, accepted, e
		}
		if !a.Duplicate && !a.Stale {
			accepted++
		}
	}
	return page.Next, accepted, nil
}
func (s Intake) Refresh(ctx context.Context, r *store.Run) error {
	i, e := s.Adapter.Fetch(ctx, r.Item)
	if errors.Is(e, NotFound) {
		if e = s.State.Cancel(ctx, r.ID); e != nil {
			return e
		}
		return NotFound
	}
	if e != nil {
		return e
	}
	if i.Ref != r.Item.Ref || i.Project != r.Item.Project {
		return Denied
	}
	if domain.Key(i) == domain.Key(r.Item) {
		return nil
	}
	if _, e = s.accept(ctx, Event{"refresh:" + domain.Key(i), i}); e != nil {
		return e
	}
	return domain.ErrStale
}
func (s Intake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" || r.URL.Path != "/events" {
		http.NotFound(w, r)
		return
	}
	raw, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if e != nil {
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		return
	}
	ev, e := s.Adapter.ParseEvent(r.Context(), r.Header, raw)
	if e == nil {
		_, e = s.accept(r.Context(), ev)
	}
	switch {
	case e == nil:
		w.WriteHeader(http.StatusAccepted)
	case errors.Is(e, Denied):
		w.WriteHeader(http.StatusForbidden)
	case errors.Is(e, Unsupported):
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(e, Malformed), errors.Is(e, domain.ErrInvalid), errors.Is(e, domain.ErrConflict), errors.Is(e, domain.ErrDenied):
		w.WriteHeader(http.StatusBadRequest)
	default:
		w.WriteHeader(http.StatusServiceUnavailable)
	}
}
