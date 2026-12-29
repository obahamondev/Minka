// Package tracker translates scoped provider operations into domain items.
package tracker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/obahamondev/Minka/internal/domain"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	NotFound    = errors.New("tracker item not found")
	Denied      = errors.New("tracker scope denied")
	Transient   = errors.New("tracker unavailable")
	Malformed   = errors.New("malformed tracker response")
	Unsupported = errors.New("unsupported tracker operation")
	atom        = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,99}$")
	number      = regexp.MustCompile("^[1-9][0-9]{0,18}$")
)

type RetryAfter struct{ Delay time.Duration }

func (r RetryAfter) Error() string { return "tracker rate limited" }

type Page struct {
	Items []domain.Item
	Next  string
}
type Event struct {
	Delivery string
	Item     domain.Item
}
type Patch struct{ State, Run string }
type Adapter interface {
	Discover(context.Context, string) (Page, error)
	Fetch(context.Context, domain.Item) (domain.Item, error)
	ParseEvent(context.Context, http.Header, []byte) (Event, error)
	Update(context.Context, domain.Item, Patch, string) (string, error)
}
type Credentials interface {
	Resolve(context.Context, string, string) ([]byte, error)
}
type Binding struct {
	ID, Project, Provider, Scope, Ready                                     string
	Tenant, TitleProperty, BodyProperty, StatusProperty, DependencyProperty string
	AllowComments, InternalDependencies                                     bool
	Actors                                                                  []string
	PublisherID                                                             int64 `json:",omitempty"`
}
type Client struct {
	Target      Target // Optional private controls for the console's pre-registered destination.
	JiraBasic   bool   // Only for private Atlassian site credentials (base64 email + API token).
	PublicRead  bool
	Binding     Binding
	Credentials Credentials
	Transport   http.RoundTripper
	Now         func() time.Time
}
type object = map[string]any

func (c Client) Source() (Binding, error) {
	_, err := c.base()
	if err != nil {
		return Binding{}, err
	}
	return c.Binding, nil
}
func (c Client) base() (string, error) {
	b := c.Binding
	if !c.Target.ValidFor(b) || !domain.ID(b.ID) || !domain.ID(b.Project) || b.Ready == "" || !atom.MatchString(b.Scope) && b.Provider != "github" {
		return "", Denied
	}
	switch b.Provider {
	case "github":
		owner, repo, ok := strings.Cut(b.Scope, "/")
		if !ok || !atom.MatchString(owner) || !atom.MatchString(repo) {
			return "", Denied
		}
		return "https://api.github.com/repos/" + b.Scope, nil
	case "jira":
		if !regexp.MustCompile("^[a-z0-9-]{1,63}$").MatchString(b.Tenant) || !regexp.MustCompile("^[A-Z][A-Z0-9_]*$").MatchString(b.Scope) {
			return "", Denied
		}
		return "https://" + b.Tenant + ".atlassian.net/rest/api/3", nil
	case "linear":
		return "https://api.linear.app/graphql", nil
	case "notion":
		if b.TitleProperty == "" || b.BodyProperty == "" || b.StatusProperty == "" {
			return "", Denied
		}
		return "https://api.notion.com/v1", nil
	case "slack":
		if !strings.HasPrefix(b.Scope, "C") || len(b.Actors) == 0 || !atom.MatchString(b.Tenant) {
			return "", Denied
		}
		return "https://slack.com/api", nil
	}
	return "", Unsupported
}
func (c Client) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}
func (c Client) call(ctx context.Context, method, path string, payload, out any, write bool) error {
	scope := "read"
	if write {
		scope = "comment"
	}
	return c.exchange(ctx, method, path, payload, out, scope)
}

func (c Client) exchange(ctx context.Context, method, path string, payload, out any, scope string) error {
	base, e := c.base()
	if e != nil {
		return e
	}
	write := scope == "comment" || scope == "create"
	if scope == "create" || scope == "publisher" {
		if !c.canPublish() {
			return Denied
		}
		if scope == "publisher" {
			if !c.publisherRead(method, path, payload) {
				return Denied
			}
			if c.Binding.Provider == "github" {
				base = "https://api.github.com"
			}
			scope = "create"
		} else if !c.createRequest(method, path, payload) {
			return Denied
		}
	} else if scope != "read" && scope != "comment" {
		return Denied
	}
	if c.PublicRead && (c.Binding.Provider != "github" || method != "GET" || write || payload != nil || c.Binding.AllowComments || c.Credentials != nil) {
		return Denied
	}
	if scope == "comment" && !c.Binding.AllowComments || !c.PublicRead && c.Credentials == nil {
		return Denied
	}
	if c.Binding.Provider == "jira" && strings.HasPrefix(path, "/rest/") {
		if scope != "read" || method != "GET" || !number.MatchString(c.Target.BoardID) ||
			(path != "/rest/agile/1.0/board/"+c.Target.BoardID && !strings.HasPrefix(path, "/rest/software/1.0/board/"+c.Target.BoardID+"/issue?")) {
			return Denied
		}
		base = strings.TrimSuffix(base, "/rest/api/3")
	}
	var token []byte
	if !c.PublicRead {
		token, e = c.Credentials.Resolve(ctx, c.Binding.ID, scope)
		if e != nil || len(token) == 0 {
			return Denied
		}
		defer clear(token)
	}
	var raw []byte
	if payload != nil {
		raw, e = json.Marshal(payload)
		if e != nil {
			return Malformed
		}
	}
	req, e := http.NewRequestWithContext(ctx, method, base+path, bytes.NewReader(raw))
	if e != nil {
		return Malformed
	}
	if !c.PublicRead {
		req.Header.Set("Authorization", "Bearer "+string(token))
	}
	if c.Binding.Provider == "jira" && c.JiraBasic {
		req.Header.Set("Authorization", "Basic "+string(token))
	}
	if c.Binding.Provider == "linear" {
		req.Header.Set("Authorization", string(token))
	}
	// Force revalidation of tracker state and exact CI evidence.
	if method == "GET" {
		req.Header.Set("Cache-Control", "no-cache")
	}
	req.Header.Set("Content-Type", "application/json")
	if c.Binding.Provider == "notion" {
		req.Header.Set("Notion-Version", "2025-09-03")
	}
	if c.Binding.Provider == "github" {
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("X-GitHub-Api-Version", "2026-03-10")
	}
	client := http.Client{Transport: c.Transport, Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, e := client.Do(req)
	if e != nil {
		if write {
			return domain.ErrUnknown
		}
		return Transient
	}
	defer resp.Body.Close()
	// GitHub also reports exhausted limits with HTTP 403. Honor the
	// advertised pause without sleeping inside an agent or SQL transaction.
	linearLimit := false
	if c.Binding.Provider == "linear" && (resp.StatusCode == 400 || resp.StatusCode == 429) {
		// Linear can report rate limiting through GraphQL's error extension
		// with HTTP 400 instead of HTTP 429. Do not return upstream messages.
		var limited struct {
			Errors []struct{ Extensions struct{ Code string } }
		}
		if json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&limited) == nil {
			for _, v := range limited.Errors {
				if v.Extensions.Code == "RATELIMITED" {
					linearLimit = true
				}
			}
		}
	}
	if linearLimit || resp.StatusCode == 429 || resp.StatusCode == 403 && (resp.Header.Get("Retry-After") != "" || resp.Header.Get("X-RateLimit-Remaining") == "0") {
		seconds, _ := strconv.Atoi(resp.Header.Get("Retry-After"))
		if seconds <= 0 {
			if until, e := http.ParseTime(resp.Header.Get("Retry-After")); e == nil {
				seconds = int(until.Sub(c.now()).Seconds()) + 1
			}
		}
		if reset, e := strconv.ParseInt(resp.Header.Get("X-RateLimit-Reset"), 10, 64); e == nil && reset > c.now().Unix() {
			seconds = max(seconds, int(reset-c.now().Unix()))
		}
		if c.Binding.Provider == "linear" {
			for _, name := range []string{"X-RateLimit-Requests-Reset", "X-RateLimit-Complexity-Reset"} {
				if stamp, e := strconv.ParseInt(resp.Header.Get(name), 10, 64); e == nil && stamp > c.now().UnixMilli() {
					seconds = max(seconds, int((stamp-c.now().UnixMilli()-1)/1000)+1)
				}
			}
			if seconds <= 0 {
				seconds = 60
			}
		}
		return RetryAfter{time.Duration(max(10, min(seconds, 86400))) * time.Second}
	}
	switch resp.StatusCode {
	case 404:
		return NotFound
	case 401, 403:
		return Denied
	}
	if resp.StatusCode >= 500 || resp.StatusCode == 408 {
		if write {
			return domain.ErrUnknown
		}
		return Transient
	}
	expected := http.StatusCreated
	if c.Binding.Provider == "linear" {
		expected = http.StatusOK
	}
	if scope == "create" && write && resp.StatusCode >= 200 && resp.StatusCode < 300 && resp.StatusCode != expected {
		return domain.ErrUnknown
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Malformed
	}
	b, e := io.ReadAll(io.LimitReader(resp.Body, (4<<20)+1))
	if e != nil || len(b) > 4<<20 || json.Unmarshal(b, out) != nil {
		if write {
			return domain.ErrUnknown
		}
		return Malformed
	}
	return nil
}
func (c Client) scoped(i domain.Item) bool {
	return i.Project == c.Binding.Project && i.Binding == c.Binding.ID && atom.MatchString(i.Native)
}
func (c Client) Discover(ctx context.Context, cursor string) (Page, error) {
	if _, e := c.base(); e != nil {
		return Page{}, e
	}
	if len(cursor) > 1024 {
		return Page{}, Malformed
	}
	if c.Binding.Provider == "github" {
		return c.githubPage(ctx, cursor)
	}
	return c.otherPage(ctx, cursor)
}
func (c Client) Fetch(ctx context.Context, i domain.Item) (domain.Item, error) {
	if !c.scoped(i) {
		return domain.Item{}, Denied
	}
	if c.Binding.Provider == "github" {
		if !number.MatchString(i.External) {
			return domain.Item{}, Denied
		}
		var issue githubIssue
		if e := c.call(ctx, "GET", "/issues/"+i.External, nil, &issue, false); e != nil {
			if errors.Is(e, NotFound) {
				// Inaccessible private repositories can also return a 404.
				// Confirm that the binding still has issue-list permission.
				var visible []githubIssue
				check := c.call(ctx, "GET", "/issues?state=all&per_page=1", nil, &visible, false)
				if errors.Is(check, NotFound) || check == nil && visible == nil {
					return domain.Item{}, Denied
				}
				if check != nil {
					return domain.Item{}, check
				}
			}
			return domain.Item{}, e
		}
		got, e := c.githubItem(ctx, issue)
		if e != nil {
			return domain.Item{}, e
		}
		if got.Ref != i.Ref || got.External != i.External {
			return domain.Item{}, Denied
		}
		return got, nil
	}
	item, err := c.byID(ctx, i.Native)
	// These APIs may hide inaccessible records as missing. A signed
	// terminal revision is required before cancelling local work.
	if errors.Is(err, NotFound) {
		return domain.Item{}, Denied
	}
	return item, err
}
func (c Client) Update(ctx context.Context, i domain.Item, p Patch, key string) (string, error) {
	if !c.Binding.AllowComments || !c.scoped(i) || !domain.Digest(key) || !domain.Digest(p.Run) {
		return "", Denied
	}
	text, e := message(p, key)
	if e != nil {
		return "", e
	}
	if c.Binding.Provider == "github" && c.Binding.PublisherID <= 0 {
		return "", Denied
	}
	if c.Binding.Provider == "slack" {
		return c.replySlack(ctx, i, text)
	}
	fresh, e := c.Fetch(ctx, i)
	if e != nil {
		return "", e
	}
	if fresh.Revision != i.Revision || fresh.ContentRevision() != i.ContentRevision() {
		return "", domain.ErrStale
	}
	var body any
	path := ""
	switch c.Binding.Provider {
	case "github":
		path = "/issues/" + i.External + "/comments"
		body = object{"body": text}
	case "jira":
		path = "/issue/" + i.Native + "/comment"
		body = object{"body": object{"version": 1, "type": "doc", "content": []object{{"type": "paragraph", "content": []object{{"type": "text", "text": text}}}}}}
	case "linear":
		body = object{"query": "mutation Add($input: CommentCreateInput!) { commentCreate(input: $input) { success comment { id } } }", "variables": object{"input": object{"issueId": i.Native, "body": text}}}
	case "notion":
		path = "/comments"
		body = object{"parent": object{"page_id": i.Native}, "rich_text": []object{{"text": object{"content": text}}}}
	default:
		return "", Unsupported
	}
	if c.Binding.Provider == "github" {
		var posted githubComment
		if e = c.call(ctx, "POST", path, body, &posted, true); e != nil {
			return "", e
		}
		if !c.validComment(i, text, posted) {
			return "", domain.ErrUnknown
		}
		return strconv.FormatInt(posted.ID, 10), nil
	}
	var result struct {
		ID   json.RawMessage
		Data struct {
			CommentCreate struct {
				Success bool
				Comment struct{ ID string }
			}
		}
	}
	if e = c.call(ctx, "POST", path, body, &result, true); e != nil {
		return "", e
	}
	if c.Binding.Provider == "linear" {
		v := result.Data.CommentCreate
		if !v.Success || v.Comment.ID == "" {
			return "", domain.ErrUnknown
		}
		return v.Comment.ID, nil
	}
	id := strings.Trim(string(result.ID), "\"")
	if !atom.MatchString(id) || id == "null" {
		return "", domain.ErrUnknown
	}
	return id, nil
}
