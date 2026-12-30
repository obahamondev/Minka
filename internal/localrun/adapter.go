package localrun

// The rehearsal exercises the production parsers with an in-process, read-only
// RoundTripper. It has no fallback client, DNS lookup, token store or write API.
import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/tracker"
)

type mapping struct {
	Provider string `json:"provider"`
	Scope    string `json:"scope"`
	Resource string `json:"resource"`
	Native   string `json:"native"`
	External string `json:"external"`
	Ready    string `json:"ready"`
	Path     string `json:"path"`
}

var catalogs = []mapping{
	{"github", "example/readiness", "701", "81021", "21", "factory:ready", "/pulse"},
	{"jira", "OPS", "702", "81022", "OPS-22", "11001", "/health"},
	{"linear", "lab-team", "lab-team", "lab-issue-23", "LAB-23", "state-ready", "/ready"},
}

func catalog(provider string) (mapping, bool) {
	for _, v := range catalogs {
		if v.Provider == provider {
			return v, true
		}
	}
	return mapping{}, false
}

// No provider envelopes or user text are accepted at this boundary.
type mockFeed struct {
	mapping
	base      string
	serial    int
	closed    bool
	modified  int64
	limited   bool
	ephemeral string
}

func (m mockFeed) draft() Draft {
	value := "healthy"
	if m.serial%2 == 0 {
		value = "ready"
	}
	return Draft{Title: "Expose service readiness", Path: m.Path, Status: value}
}
func (m mockFeed) client(now time.Time) tracker.Client {
	b := tracker.Binding{ID: "test-" + m.Provider, Project: project, Provider: m.Provider, Scope: m.Scope, Ready: m.Ready}
	if m.Provider == "jira" {
		b.Tenant = "minka-test"
	}
	return tracker.Client{Target: tracker.Target{ResourceID: m.Resource}, Binding: b, Credentials: m, Transport: m, Now: func() time.Time { return now }}
}
func (m mockFeed) Resolve(_ context.Context, id, scope string) ([]byte, error) {
	if id != "test-"+m.Provider || m.ephemeral == "" || (scope != "read" && scope != "webhook") {
		return nil, tracker.Denied
	}
	return []byte(domain.Key("in-process-only", m.ephemeral, scope)), nil
}

type envelopeFields = map[string]any

func (m mockFeed) issue() envelopeFields {
	d := m.draft()
	body := "GET " + d.Path + " returns 200 with a JSON status of " + d.Status
	at := time.UnixMilli(m.modified).UTC()
	status := m.Ready
	if m.closed {
		status = "closed"
	}
	switch m.Provider {
	case "github":
		if !m.closed {
			status = "open"
		}
		id, _ := strconv.Atoi(m.Native)
		number, _ := strconv.Atoi(m.External)
		return envelopeFields{"id": id, "number": number, "repository_url": "https://api.github.com/repos/" + m.Scope, "html_url": "https://github.com/" + m.Scope + "/issues/" + m.External,
			"title": d.Title, "body": body, "updated_at": at, "labels": []envelopeFields{{"name": m.Ready}}, "state": status, "issue_dependencies_summary": envelopeFields{"blocked_by": 0}}
	case "jira":
		cat := "new"
		if m.closed {
			cat = "done"
		}
		desc := envelopeFields{"type": "doc", "version": 1, "content": []envelopeFields{{"type": "paragraph", "content": []envelopeFields{{"type": "text", "text": body}}}}}
		return envelopeFields{"id": m.Native, "key": m.External, "fields": envelopeFields{"project": envelopeFields{"id": m.Resource, "key": m.Scope}, "summary": d.Title,
			"description": desc, "updated": at, "status": envelopeFields{"id": status, "statusCategory": envelopeFields{"key": cat}}, "issuelinks": []envelopeFields{}}}
	case "linear":
		kind := "unstarted"
		if m.closed {
			kind = "completed"
		}
		return envelopeFields{"id": m.Native, "identifier": m.External, "title": d.Title, "description": body, "team": envelopeFields{"id": m.Scope}, "updatedAt": at,
			"url": "https://linear.app/example/issue/" + m.External, "state": envelopeFields{"id": status, "type": kind}, "inverseRelations": envelopeFields{"nodes": []envelopeFields{}, "pageInfo": envelopeFields{"hasNextPage": false}}}
	}
	return nil
}

// Reject unrecognized paths, scope changes and every remote mutation, even
// when a caller uses the GraphQL POST verb.
func (m mockFeed) response(r *http.Request) (any, error) {
	if r.URL.Scheme != "https" || r.URL.User != nil || r.URL.Fragment != "" || r.Header.Get("Authorization") == "" {
		return nil, tracker.Denied
	}
	path := r.URL.RequestURI()
	switch m.Provider {
	case "github":
		if r.Method != "GET" || r.URL.Host != "api.github.com" {
			break
		}
		base := "/repos/" + m.Scope
		switch path {
		case base:
			return envelopeFields{"id": 701, "full_name": m.Scope, "has_issues": true, "private": true}, nil
		case base + "/issues?state=all&per_page=1":
			return []envelopeFields{m.issue()}, nil
		case base + "/git/ref/heads/main":
			return envelopeFields{"ref": "refs/heads/main", "object": envelopeFields{"type": "commit", "sha": m.base}}, nil
		case base + "/issues/" + m.External:
			return m.issue(), nil
		}
	case "jira":
		if r.Method != "GET" || r.URL.Host != "minka-test.atlassian.net" {
			break
		}
		switch path {
		case "/rest/api/3/project/" + m.Scope:
			return envelopeFields{"id": m.Resource, "key": m.Scope}, nil
		case "/rest/api/3/mypermissions?projectId=" + m.Resource + "&permissions=BROWSE_PROJECTS":
			return envelopeFields{"permissions": envelopeFields{"BROWSE_PROJECTS": envelopeFields{"havePermission": true}}}, nil
		case "/rest/api/3/issue/" + m.Native:
			return m.issue(), nil
		}
	case "linear":
		if r.Method != "POST" || r.URL.Host != "api.linear.app" || path != "/graphql" || r.Body == nil {
			break
		}
		var q struct {
			Query     string
			Variables struct{ ID string }
		}
		if json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&q) != nil || strings.Contains(q.Query, "mutation") {
			break
		}
		if strings.HasPrefix(q.Query, "query ValidateTeam(") && q.Variables.ID == m.Scope {
			return envelopeFields{"data": envelopeFields{"team": envelopeFields{"id": m.Scope, "issues": envelopeFields{"nodes": []envelopeFields{{"id": m.Native}}}}}}, nil
		}
		if strings.HasPrefix(q.Query, "query One(") && q.Variables.ID == m.Native {
			return envelopeFields{"data": envelopeFields{"issue": m.issue()}}, nil
		}
	}
	return nil, tracker.Denied
}

func (m mockFeed) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Body != nil {
		defer r.Body.Close()
	}
	v, err := m.response(r)
	if err != nil {
		return nil, err
	}
	h := http.Header{"Content-Type": {"application/json"}}
	code := 200
	if m.limited {
		code = 429
		h.Set("Retry-After", "10")
		v = envelopeFields{}
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: code, Header: h, Body: io.NopCloser(bytes.NewReader(raw)), Request: r}, nil
}

func (m mockFeed) envelope(ctx context.Context, now time.Time) (http.Header, []byte, error) {
	headers := make(http.Header)
	key, err := m.Resolve(ctx, "test-"+m.Provider, "webhook")
	if err != nil {
		return nil, nil, err
	}
	defer clear(key)
	delivery := domain.Key("synthetic.delivery", m.Provider, m.Native, m.serial)
	var v envelopeFields
	name, prefix := "X-Hub-Signature-256", "sha256="
	switch m.Provider {
	case "github":
		headers.Set("X-GitHub-Event", "issues")
		headers.Set("X-GitHub-Delivery", delivery)
		v = envelopeFields{"repository": envelopeFields{"full_name": m.Scope}, "issue": m.issue()}
	case "jira":
		name = "X-Hub-Signature"
		v = envelopeFields{"issue": m.issue()}
	case "linear":
		name, prefix = "Linear-Signature", ""
		headers.Set("Linear-Delivery", delivery)
		v = envelopeFields{"type": "Issue", "webhookTimestamp": now.UnixMilli(), "data": envelopeFields{"id": m.Native}}
	default:
		return nil, nil, tracker.Denied
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, nil, err
	}
	mac := hmac.New(sha256.New, key)
	mac.Write(raw)
	headers.Set(name, prefix+hex.EncodeToString(mac.Sum(nil)))
	return headers, raw, nil
}

func (m mockFeed) observe(ctx context.Context, now time.Time, hook bool) (tracker.Connection, domain.Item, string, error) {
	c := m.client(now)
	conn, err := c.Probe(ctx, "main")
	if err != nil {
		return conn, domain.Item{}, "", err
	}
	if conn.Resource != m.Resource || m.Provider == "github" && conn.Head != m.base {
		return conn, domain.Item{}, "", domain.ErrDenied
	}
	item, err := c.Fetch(ctx, domain.Item{Ref: domain.Ref{Binding: c.Binding.ID, Native: m.Native}, Project: project, External: m.External})
	if err != nil {
		return conn, domain.Item{}, "", err
	}
	if item.External != m.External || !item.DependenciesKnown || len(item.BlockedBy) != 0 || item.Updated.UnixMilli() != m.modified ||
		item.Title != m.draft().Title || item.Body != "GET "+m.Path+" returns 200 with a JSON status of "+m.draft().Status ||
		(!m.closed && item.Disposition() != "ready") || m.closed && item.Disposition() != "canceled" {
		return conn, domain.Item{}, "", domain.ErrStale
	}
	if !hook {
		return conn, item, "", nil
	}
	h, raw, err := m.envelope(ctx, now)
	if err != nil {
		return conn, item, "", err
	}
	ev, err := c.ParseEvent(ctx, h, raw)
	if err != nil || domain.Key(ev.Item) != domain.Key(item) {
		return conn, item, "", domain.ErrDenied
	}
	return conn, item, ev.Delivery, nil
}
