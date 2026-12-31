package tracker

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/store"
)

func TestInspectUncertainComment(t *testing.T) {
	ctx := t.Context()
	c := github()
	c.Binding.AllowComments = true
	c.Binding.PublisherID = 42
	raw := strings.Replace(issue, "Details", "", 1)
	item := parseIssue(t, c, raw)
	writes := 0
	page := "[]"
	var posted string
	c.Transport = transport(func(r *http.Request) (*http.Response, error) {
		switch {
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/issues/17/comments"):
			writes++
			b, _ := io.ReadAll(r.Body)
			posted = string(b)
			return nil, errors.New("reply lost")
		case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/issues/17"):
			return reply(200, raw), nil
		case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/issues/17/comments"):
			return reply(200, page), nil
		default:
			t.Fatal(r.Method, r.URL)
			return nil, Denied
		}
	})
	s := trackerDB(t, c)
	a, e := s.accept(ctx, Event{"admit", item})
	if e != nil || a.State != "blocked" {
		t.Fatal(a, e)
	}
	if e = s.SyncOne(ctx, "other"); !errors.Is(e, Denied) {
		t.Fatal(e)
	}
	if e = s.SyncOne(ctx, item.Binding); !errors.Is(e, domain.ErrUnknown) || writes != 1 {
		t.Fatal(e, writes)
	}
	target := store.TrackerTarget(item.Binding)
	keys, e := s.State.Uncertain(ctx, target)
	if e != nil || len(keys) != 1 {
		t.Fatal(e, keys)
	}
	key := keys[0]
	body, _ := message(Patch{State: "blocked", Run: a.ID}, key)
	if !strings.Contains(posted, body) {
		t.Fatal("unexpected payload")
	}
	exact := fmt.Sprintf(`{"id":5,"user":{"id":42},"body":%q,"issue_url":"https://api.github.com/repos/demo/service/issues/17","created_at":"2026-01-02T00:00:00Z","updated_at":"2026-01-02T00:00:00Z"}`, body)
	for _, bad := range []string{"", strings.Replace(exact, "42}", "41}", 1), strings.Replace(exact, "00:00:00", "00:00:04", 1), strings.Replace(exact, "issues/17", "issues/18", 1), strings.Replace(exact, "blocked", "waiting", 1)} {
		page = "[" + bad + "]"
		if e = s.ReconcileUpdate(ctx, item.Binding, key); !errors.Is(e, domain.ErrWait) {
			t.Fatal("untrusted receipt accepted", e)
		}
	}
	page = "[" + exact + "," + exact + "]"
	if e = s.ReconcileUpdate(ctx, item.Binding, key); !errors.Is(e, domain.ErrConflict) {
		t.Fatal("ambiguous acknowledgement", e)
	}
	page = "[" + exact + "]"
	n, e := s.State.PendingNotice(ctx, target, key)
	if e != nil {
		t.Fatal(e)
	}
	wrong := n
	wrong.Event.Version++
	if e = s.State.ConfirmNotice(ctx, wrong, "5"); e == nil {
		t.Fatal("wrong version accepted")
	}
	if e = s.ReconcileUpdate(ctx, item.Binding, key); e != nil {
		t.Fatal(e)
	}
	if e = s.State.ConfirmNotice(ctx, n, "5"); e != nil {
		t.Fatal(e)
	}
	if e = s.State.ConfirmNotice(ctx, n, "6"); !errors.Is(e, domain.ErrConflict) {
		t.Fatal(e)
	}
	if keys, e = s.State.Uncertain(ctx, target); e != nil || len(keys) != 0 || writes != 1 {
		t.Fatal(keys, e, writes)
	}
}
