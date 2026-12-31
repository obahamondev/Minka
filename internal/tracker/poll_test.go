package tracker

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/store"
	"github.com/obahamondev/Minka/internal/workflow"
)

func TestDurablePages(t *testing.T) {
	ctx := t.Context()
	raw, e := os.ReadFile("../../workflows/mvp.yaml")
	if e != nil {
		t.Fatal(e)
	}
	w, e := workflow.Parse(raw)
	if e != nil {
		t.Fatal(e)
	}
	w.Mode = "preview"
	c := github()
	calls := 0
	c.Transport = transport(func(r *http.Request) (*http.Response, error) {
		calls++
		page := r.URL.Query().Get("page")
		switch calls {
		case 1:
			if page != "1" {
				t.Fatal(page)
			}
			return reply(200, "["+issue+strings.Repeat(`,{"pull_request":{}}`, 49)+"]"), nil
		case 2:
			if page != "2" {
				t.Fatal("restart lost next page", page)
			}
			return reply(200, "["+issue+"]"), nil
		case 3:
			if page != "1" {
				t.Fatal(page)
			}
			response := reply(403, "{}")
			response.Header.Set("X-RateLimit-Remaining", "0")
			response.Header.Set("Retry-After", "172800")
			return response, nil
		default:
			t.Fatal("unexpected extra read")
			return nil, Denied
		}
	})
	dbfile := filepath.Join(t.TempDir(), "state")
	open := func() Intake {
		db, e := store.SQLite(ctx, dbfile)
		if e != nil {
			t.Fatal(e)
		}
		return Intake{c, db, w, store.Profile{Project: c.Binding.Project, Version: "v1", Policy: domain.Key(c.Binding), Base: "18aa8b079a5f5f251788b77a7f87091be63d31f0", Target: "inbox", Build: "none", Scenario: "intake"}}
	}
	s := open()
	if next, count, e := s.PollOnce(ctx, ""); e != nil || count != 1 || next != "2" {
		t.Fatal(next, count, e)
	}
	s.State.Close()
	s = open()
	if next, count, e := s.PollOnce(ctx, ""); e != nil || count != 0 || next != "" {
		t.Fatal(next, count, e)
	}
	var delay RetryAfter
	if _, _, e = s.PollOnce(ctx, ""); !errors.As(e, &delay) || delay.Delay != 48*time.Hour {
		t.Fatal(e)
	}
	if e := s.State.Close(); e != nil {
		t.Fatal(e)
	}
	s = open()
	defer s.State.Close()
	if _, _, e = s.PollOnce(ctx, ""); !errors.Is(e, domain.ErrWait) || calls != 3 {
		t.Fatal("rate limit ignored", e)
	}
	ids, err := s.State.List(ctx)
	if err != nil || len(ids) != 1 {
		t.Fatal(err)
	}
	r, err := s.State.Load(ctx, ids[0])
	if err != nil {
		t.Fatal(err)
	}
	c.Transport = transport(func(req *http.Request) (*http.Response, error) { return reply(404, "{}"), nil })
	s.Adapter = c
	if err = s.Refresh(ctx, r); !errors.Is(err, Denied) {
		t.Fatal("unverified deletion", err)
	}
	current, err := s.State.Current(ctx, r.Item.Ref)
	if err != nil || current.State != "queued" {
		t.Fatal("canceled on lost scope", err)
	}
	c.Transport = transport(func(req *http.Request) (*http.Response, error) {
		closed := strings.NewReplacer("2026-01-01", "2026-01-02", `"open"`, `"closed"`).Replace(issue)
		return reply(200, closed), nil
	})
	s.Adapter = c
	if err = s.Refresh(ctx, r); !errors.Is(err, domain.ErrStale) {
		t.Fatal("expected new revision", err)
	}
	current, err = s.State.Current(ctx, r.Item.Ref)
	if err != nil || current.State != "canceled" || current.ID == r.ID {
		t.Fatal("closed issue did not supersede", err)
	}
	c.Binding.Scope = "other/service"
	s.Profile.Policy = domain.Key(c.Binding)
	s.Adapter = c
	if _, _, e = s.PollOnce(ctx, ""); !errors.Is(e, domain.ErrDenied) {
		t.Fatal("scope replacement", e)
	}
	if calls != 3 {
		t.Fatal(calls)
	}
}
func TestGitHubMissingScope(t *testing.T) {
	c := github()
	var v githubIssue
	if e := json.Unmarshal([]byte(issue), &v); e != nil {
		t.Fatal(e)
	}
	i, e := c.githubItem(t.Context(), v)
	if e != nil {
		t.Fatal(e)
	}
	for _, tc := range []struct {
		status int
		want   error
	}{{404, Denied}, {403, Denied}, {503, Transient}, {200, NotFound}} {
		calls := 0
		c.Transport = transport(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.URL.Path == "/repos/demo/service/issues/17" {
				return reply(404, "{}"), nil
			}
			if r.URL.Path != "/repos/demo/service/issues" || r.Method != "GET" {
				t.Fatal(r.URL)
			}
			return reply(tc.status, "[]"), nil
		})
		if _, e = c.Fetch(t.Context(), i); !errors.Is(e, tc.want) || calls != 2 {
			t.Fatal(tc, e, calls)
		}
	}
}
