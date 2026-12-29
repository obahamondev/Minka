package tracker

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/obahamondev/Minka/internal/domain"
	"net/http"
	"strings"
	"testing"
)

type probeVault struct{}

func (probeVault) Resolve(_ context.Context, alias, permission string) ([]byte, error) {
	if alias != "gh:sample" || (permission != "read" && permission != "create") {
		return nil, Denied
	}
	return []byte(permission), nil
}

func TestIssueScopeAndReceipt(t *testing.T) {
	c := github()
	c.Credentials = probeVault{}
	c.Binding.PublisherID = 42
	sha := strings.Repeat("b", 40)
	draft := IssueDraft{"Title", "First request", domain.Key("delivery")}
	posted := map[string]any{"title": draft.Title, "body": draft.Content(), "repository_url": "https://api.github.com/repos/demo/service", "html_url": "https://github.com/demo/service/issues/8", "id": 99, "number": 8, "state": "open", "user": map[string]int{"id": 42}}
	var writeCount int
	var rows []map[string]any
	actor := "42"
	resource := "123"
	c.Transport = transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.github.com" {
			t.Fatal(r.URL)
		}
		mode := "read"
		if r.URL.Path == "/user" || r.Method == "POST" {
			mode = "create"
		}
		if r.Header.Get("Authorization") != "Bearer "+mode {
			t.Fatal("wrong scope")
		}
		switch r.Method + " " + r.URL.RequestURI() {
		case "GET /user":
			return reply(200, `{"id":`+actor+"}"), nil
		case "GET /repos/demo/service":
			return reply(200, `{"full_name":"demo/service","id":`+resource+`,"has_issues":true}`), nil
		case "GET /repos/demo/service/issues?state=all&per_page=1":
			return reply(200, "[]"), nil
		case "GET /repos/demo/service/git/ref/heads/topic/pin":
			return reply(200, `{"ref":"refs/heads/topic/pin","object":{"type":"commit","sha":"`+sha+`"}}`), nil
		case "POST /repos/demo/service/issues":
			writeCount++
			var body map[string]string
			if json.NewDecoder(r.Body).Decode(&body) != nil || len(body) != 2 || body["title"] != draft.Title || body["body"] != draft.Content() {
				t.Fatal("payload mismatch")
			}
			b, _ := json.Marshal(posted)
			return reply(201, string(b)), nil
		case "GET /repos/demo/service/issues?state=all&sort=created&direction=desc&per_page=100&page=1":
			b, _ := json.Marshal(rows)
			return reply(200, string(b)), nil
		}
		t.Fatalf("extra request: %s", r.URL)
		return nil, Denied
	})
	pin, e := c.Probe(t.Context(), "topic/pin")
	if e != nil || pin.Head != sha || pin.Resource != "123" || writeCount != 0 {
		t.Fatal(e, pin)
	}
	if _, e = c.Probe(t.Context(), "main?oops"); !errors.Is(e, Denied) {
		t.Fatal("unsafe ref")
	}
	actor = "43"
	if _, e = c.CreateIssue(t.Context(), draft, pin, func() error { return nil }); !errors.Is(e, Denied) {
		t.Fatal("identity mismatch accepted")
	}
	actor = "42"
	resource = "125"
	if _, e = c.CreateIssue(t.Context(), draft, pin, func() error { return nil }); !errors.Is(e, domain.ErrStale) {
		t.Fatal("repository replacement accepted")
	}
	resource = "123"
	if _, err := c.CreateIssue(t.Context(), draft, pin, func() error { return domain.ErrConflict }); !errors.Is(err, domain.ErrConflict) || writeCount != 0 {
		t.Fatal("ignored reservation")
	}
	result, e := c.CreateIssue(t.Context(), draft, pin, func() error { return nil })
	if e != nil || result.DependenciesClear || result.ID != "99" || result.Number != "8" || writeCount != 1 {
		t.Fatal(e, result)
	}
	rows = []map[string]any{posted}
	if r, e := c.InspectIssue(t.Context(), draft); e != nil || r != result {
		t.Fatal("receipt", e)
	}
	rows = append(rows, posted)
	if _, e := c.InspectIssue(t.Context(), draft); !errors.Is(e, domain.ErrUnknown) {
		t.Fatal("duplicate receipt")
	}
	rows = rows[:1]
	posted["body"] = "modified " + draft.Marker
	if _, e := c.InspectIssue(t.Context(), draft); !errors.Is(e, domain.ErrUnknown) {
		t.Fatal("wrong receipt")
	}
	draft.Body = "notify @team"
	if _, e := c.CreateIssue(t.Context(), draft, pin, func() error { return nil }); !errors.Is(e, Denied) || writeCount != 1 {
		t.Fatal("unauthorized write")
	}
}

func TestProjectReadCapabilities(t *testing.T) {
	c := Client{Credentials: vault{}, Binding: Binding{ID: "tracker", Project: "demo", Provider: "jira", Scope: "ABC", Tenant: "example", Ready: "ready"}}
	answer := `{"permissions":{"BROWSE_PROJECTS":{"havePermission":true}}}`
	c.Transport = transport(func(r *http.Request) (*http.Response, error) {
		switch r.Method + " " + r.URL.String() {
		case "GET https://example.atlassian.net/rest/api/3/project/ABC":
			return reply(200, `{"key":"ABC","id":"100"}`), nil
		case "GET https://example.atlassian.net/rest/api/3/mypermissions?projectId=100&permissions=BROWSE_PROJECTS":
			return reply(200, answer), nil
		case "POST https://api.linear.app/graphql":
			var body struct{ Query string }
			if json.NewDecoder(r.Body).Decode(&body) != nil || !strings.HasPrefix(body.Query, "query ValidateTeam(") {
				t.Fatal("not a read")
			}
			return reply(200, answer), nil
		}
		t.Fatal(r.URL)
		return nil, Denied
	})
	if r, e := c.Probe(t.Context(), ""); e != nil || r.Resource != "100" {
		t.Fatal(e)
	}
	answer = `{"permissions":{}}`
	if _, e := c.Probe(t.Context(), ""); !errors.Is(e, Denied) {
		t.Fatal("no browse permission")
	}
	c.Binding.Provider = "linear"
	c.Binding.Scope = "team-7"
	answer = `{"data":{"team":{"id":"team-7","issues":{"nodes":[]}}}}`
	if r, e := c.Probe(t.Context(), ""); e != nil || r.Resource != "team-7" {
		t.Fatal(e)
	}
	answer = `{"data":{"team":{"id":"team-7","issues":{"nodes":[]}}},"errors":[{}]}`
	if _, e := c.Probe(t.Context(), ""); !errors.Is(e, Denied) {
		t.Fatal("partial graphql result")
	}
}
