package tracker

import (
	"context"
	"errors"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/store"
	"github.com/obahamondev/Minka/internal/workflow"
	"io"
	"net/http"
	"time"
)

type boundSource interface{ Source() (Binding, error) }

type Intake struct {
	Adapter  Adapter
	State    *store.DB
	Workflow workflow.Workflow
	Profile  store.Profile
}

func (s Intake) accept(ctx context.Context, e Event) (store.Admission, error) {
	if src, ok := s.Adapter.(boundSource); ok {
		b, err := src.Source()
		if err != nil || e.Item.Binding != b.ID || b.Project != e.Item.Project {
			return store.Admission{}, Denied
		}
		if s.Profile.Target == "inbox" && s.Profile.Policy != domain.Key(b) {
			return store.Admission{}, Denied
		}
	}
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
	if len(page.Items) > 50 {
		return cursor, 0, Malformed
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

// PollOnce acquires a short-lived binding lease and reads one bounded page.
// A crashed caller leaves the previous cursor in place for idempotent replay.
func (s Intake) PollOnce(ctx context.Context, initial string) (string, int, error) {
	return s.PollBound(ctx, initial, s.Profile.Policy)
}

// PollBound lets an operator pin the adapter separately when the profile
// also covers a runtime, review rules, QA runner and delivery policies.
func (s Intake) PollBound(ctx context.Context, initial, scope string) (string, int, error) {
	source, ok := s.Adapter.(boundSource)
	if !ok {
		return "", 0, Unsupported
	}
	b, e := source.Source()
	if e != nil {
		return "", 0, e
	}
	if b.Project != s.Profile.Project || scope != domain.Key(b) || s.Profile.Target == "inbox" && scope != s.Profile.Policy || b.Provider == "slack" {
		return "", 0, Denied
	}
	lease, e := s.State.StartPoll(ctx, b.ID, s.Profile.Policy, initial)
	if e != nil {
		return "", 0, e
	}
	fetch, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	next, count, err := s.Poll(fetch, lease.Cursor)
	var retry RetryAfter
	var delay time.Duration
	if err == nil && next != "" && next == lease.Cursor {
		err = Malformed
	}
	if err != nil {
		next = lease.Cursor
		switch {
		case errors.As(err, &retry):
			delay = retry.Delay
		case errors.Is(err, Transient) || errors.Is(err, context.DeadlineExceeded):
			delay = 10 * time.Second
		}
	}
	if e = s.State.FinishPoll(ctx, lease, next, delay); e != nil {
		return lease.Cursor, count, e
	}
	return next, count, err
}

func (s Intake) Refresh(ctx context.Context, r *store.Run) error {
	if r == nil || r.Profile != s.Profile || r.Item.Project != s.Profile.Project {
		return Denied
	}
	if source, ok := s.Adapter.(boundSource); ok {
		b, err := source.Source()
		if err != nil || b.ID != r.Item.Binding || b.Project != r.Item.Project || r.Profile.Target == "inbox" && r.Profile.Policy != domain.Key(b) {
			return Denied
		}
	}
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
	admitted, e := s.accept(ctx, Event{"refresh:" + domain.Key(i), i})
	if e != nil {
		return e
	}
	if admitted.Duplicate && !admitted.Stale && admitted.ID == r.ID && i.Revision == r.Item.Revision && i.Revision == i.ContentRevision() {
		return nil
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
	if source, ok := s.Adapter.(interface {
		ParseSignal(context.Context, http.Header, []byte) (store.Signal, error)
		Source() (Binding, error)
	}); ok && r.Header.Get("X-GitHub-Event") != "" && r.Header.Get("X-GitHub-Event") != "issues" {
		var notice store.Signal
		var binding Binding
		binding, e = source.Source()
		if e == nil && binding.Project != s.Profile.Project {
			e = Denied
		}
		if e == nil {
			notice, e = source.ParseSignal(r.Context(), r.Header, raw)
		}
		if e == nil && (notice.Scope != domain.Key(binding) || notice.Binding != binding.ID) {
			e = Denied
		}
		if e == nil {
			_, e = s.State.Notify(r.Context(), notice)
		}
	} else {
		var ev Event
		ev, e = s.Adapter.ParseEvent(r.Context(), r.Header, raw)
		if e == nil {
			_, e = s.accept(r.Context(), ev)
		}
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
