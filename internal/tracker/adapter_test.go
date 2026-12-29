package tracker

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/store"
	"github.com/obahamondev/Minka/internal/workflow"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type vault struct{}

func (vault) Resolve(context.Context, string, string) ([]byte, error) {
	return []byte("synthetic-test-only"), nil
}
func signature(body string) string {
	mac := hmac.New(sha256.New, []byte("synthetic-test-only"))
	mac.Write([]byte(body))
	return hex.EncodeToString(mac.Sum(nil))
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func reply(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}
}

const issue = `{"id":900,"number":17,"state":"open","labels":[{"name":"factory:ready"}],"title":"Request","body":"Details","updated_at":"2026-01-01T00:00:00Z","repository_url":"https://api.github.com/repos/demo/service","html_url":"https://github.com/demo/service/issues/17","issue_dependencies_summary":{"blocked_by":0}}`

func github() Client {
	return Client{Binding: Binding{Provider: "github", ID: "gh:sample", Scope: "demo/service", Project: "sample", Ready: "factory:ready"}, Credentials: vault{}, Transport: transport(func(r *http.Request) (*http.Response, error) { return nil, errors.New("unexpected request") })}
}
func TestSignedInboxAndPoll(t *testing.T) {
	c := github()
	c.Transport = transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.github.com" || r.URL.Path != "/repos/demo/service/issues" {
			t.Fatal(r.URL)
		}
		return reply(200, "["+issue+",{\"pull_request\":{}}]"), nil
	})
	db, e := store.SQLite(t.Context(), filepath.Join(t.TempDir(), "state.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	raw, e := os.ReadFile("../../workflows/mvp.yaml")
	if e != nil {
		t.Fatal(e)
	}
	w, e := workflow.Parse(raw)
	if e != nil {
		t.Fatal(e)
	}
	s := Intake{c, db, w, store.Profile{Project: "sample", Version: "v1", Policy: domain.Key(c.Binding), Base: "18aa8b079a5f5f251788b77a7f87091be63d31f0", Target: "inbox", Build: "none", Scenario: "intake"}}
	body := `{"repository":{"full_name":"demo/service"},"issue":` + issue + "}"
	send := func(sig string) int {
		req := httptest.NewRequest("POST", "/events", strings.NewReader(body))
		req.Header.Set("X-Hub-Signature-256", "sha256="+sig)
		req.Header.Set("X-GitHub-Event", "issues")
		req.Header.Set("X-GitHub-Delivery", "delivery")
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, req)
		return rec.Code
	}
	if send("bad") != 403 {
		t.Fatal("bad signature")
	}
	ids, e := db.Queue(t.Context(), time.Now().Unix(), 5)
	if e != nil || len(ids) != 0 {
		t.Fatal("unsigned write")
	}
	for range 2 {
		if status := send(signature(body)); status != 202 {
			t.Fatal(status)
		}
	}
	if _, n, e := s.Poll(t.Context(), ""); e != nil || n != 0 {
		t.Fatal(n, e)
	}
	ids, e = db.Queue(t.Context(), time.Now().Unix(), 5)
	if e != nil || len(ids) != 1 {
		t.Fatal(e, ids)
	}
	r, e := db.Load(t.Context(), ids[0])
	if e != nil || r.Item.Native != "900" || r.Item.External != "17" || r.Version != 1 {
		t.Fatal(e)
	}
}
func TestProviderMapping(t *testing.T) {
	for _, row := range []struct{ provider, body string }{
		{"jira", `{"issues":[{"id":"1","key":"DEV-2","fields":{"project":{"key":"DEV"},"summary":"Title","description":{"content":[{"text":"detail"}]},"updated":"2026-01-01T00:00:00.000+0000","status":{"id":"ready"},"issuelinks":[{"type":{"inward":"is blocked by"},"inwardIssue":{"key":"DEV-1","id":"9"}}]}}]}`},
		{"linear", `{"data":{"issues":{"nodes":[{"id":"1","title":"Title","description":"detail","updatedAt":"2026-01-01T00:00:00Z","state":{"id":"ready"},"team":{"id":"DEV"},"inverseRelations":{"nodes":[{"type":"blocks","issue":{"team":{"id":"DEV"},"id":"9"}}]}}]}}}`},
		{"notion", `{"results":[{"id":"1","parent":{"data_source_id":"DEV"},"last_edited_time":"2026-01-01T00:00:00Z","properties":{"title":{"title":[{"plain_text":"Title"}]},"body":{"rich_text":[{"plain_text":"detail"}]},"status":{"status":{"name":"ready"}},"deps":{"relation":[{"id":"9"}]}}}]}`},
	} {
		t.Run(row.provider, func(t *testing.T) {
			c := Client{Binding: Binding{Provider: row.provider, ID: "binding", Project: "demo", Scope: "DEV", Ready: "ready", Tenant: "demo", TitleProperty: "title", BodyProperty: "body", StatusProperty: "status"}, Credentials: vault{}, Transport: transport(func(r *http.Request) (*http.Response, error) { return reply(200, row.body), nil })}
			if row.provider == "notion" {
				c.Binding.DependencyProperty = "deps"
			}
			p, e := c.Discover(t.Context(), "")
			if e != nil || len(p.Items) != 1 {
				t.Fatal(e)
			}
			i := p.Items[0]
			if i.Disposition() != "ready" || i.Body != "detail" || len(i.BlockedBy) != 1 || i.BlockedBy[0].Native != "9" {
				t.Fatal(i)
			}
		})
	}
}
func TestSlackScope(t *testing.T) {
	c := Client{Binding: Binding{Provider: "slack", ID: "slack:demo", Project: "demo", Tenant: "T1", Scope: "C1", Actors: []string{"U1"}, Ready: "!ticket", InternalDependencies: true}, Credentials: vault{}, Now: func() time.Time { return time.Unix(1700000000, 0) }}
	body := `{"team_id":"T1","event_id":"ev","event":{"type":"message","channel":"C1","user":"U1","text":"!ticket New task","ts":"1700000000.123456"}}`
	h := http.Header{}
	h.Set("X-Slack-Request-Timestamp", "1700000000")
	h.Set("X-Slack-Signature", "v0="+signature("v0:1700000000:"+body))
	if v, e := c.ParseEvent(t.Context(), h, []byte(body)); e != nil || v.Item.Title != "New task" {
		t.Fatal(e)
	}
	if _, e := c.slackEvent([]byte(strings.Replace(body, "C1", "D1", 1))); !errors.Is(e, Denied) {
		t.Fatal(e)
	}
	if _, e := c.Discover(t.Context(), ""); !errors.Is(e, Unsupported) {
		t.Fatal(e)
	}
}
func TestNoBlindWrite(t *testing.T) {
	c := github()
	var v githubIssue
	if e := json.Unmarshal([]byte(issue), &v); e != nil {
		t.Fatal(e)
	}
	i, e := c.githubItem(t.Context(), v)
	if e != nil {
		t.Fatal(e)
	}
	c.Binding.AllowComments = true
	c.Binding.PublisherID = 42
	writes := 0
	c.Transport = transport(func(r *http.Request) (*http.Response, error) {
		if r.Method == "POST" {
			writes++
			return nil, errors.New("lost acknowledgement")
		}
		return reply(200, issue), nil
	})
	_, e = c.Update(t.Context(), i, Patch{"blocked", domain.Key("run")}, domain.Key("op"))
	if !errors.Is(e, domain.ErrUnknown) || writes != 1 {
		t.Fatal(e, writes)
	}
	i.Project = "other"
	if _, e = c.Fetch(t.Context(), i); !errors.Is(e, Denied) {
		t.Fatal(e)
	}
}
