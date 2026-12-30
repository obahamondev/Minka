package tracker

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/obahamondev/Minka/internal/domain"
)

// Connection is evidence of a read at a point in time. It never grants a write.
type Connection struct {
	Provider     string   `json:"provider"`
	Resource     string   `json:"resource_id"`
	Tenant       string   `json:"tenant,omitempty"`
	BoardID      string   `json:"board_id,omitempty"`
	ProjectID    string   `json:"project_id,omitempty"`
	Scope        string   `json:"scope"`
	Branch       string   `json:"branch,omitempty"`
	Head         string   `json:"head,omitempty"`
	Capabilities []string `json:"verified_reads"`
}

func (c Client) Probe(ctx context.Context, branch string) (Connection, error) {
	b, err := c.Source()
	if err != nil || c.PublicRead || c.Credentials == nil || !c.Target.ValidFor(b) {
		return Connection{}, Denied
	}
	if c.GitHubOnly != nil {
		conn, _, err := c.ReadGitHubIssue(ctx, branch)
		return conn, err
	}
	return c.readScope(ctx, b, branch)
}

// PublicGitHubTarget returns only the numeric repository ID. It cannot
// construct an authenticated connection or authorize a private tracker.
func PublicGitHubTarget(ctx context.Context, repo, branch, head string) (string, error) {
	c := Client{PublicRead: true, Binding: Binding{ID: "public", Project: "public", Provider: "github", Scope: repo, Ready: "factory:ready"}}
	return c.publicGitHubTarget(ctx, branch, head)
}

func (c Client) publicGitHubTarget(ctx context.Context, branch, head string) (string, error) {
	b, err := c.Source()
	if err != nil || b.Provider != "github" || !c.PublicRead || c.Credentials != nil || !domain.SHA(head) || !domain.ID(b.Scope) || domain.Sensitive([]byte(b.Scope+" "+branch)) {
		return "", Denied
	}
	info, err := c.readScope(ctx, b, branch)
	if err != nil {
		return "", err
	}
	if info.Head != head {
		return "", domain.ErrStale
	}
	return info.Resource, nil
}

func (c Client) readScope(ctx context.Context, b Binding, branch string) (Connection, error) {
	out := Connection{Provider: b.Provider, Scope: b.Scope}
	switch b.Provider {
	case "github":
		if !domain.ID(branch) || branch == "HEAD" {
			return Connection{}, Denied
		}
		for _, part := range strings.Split(branch, "/") {
			if !atom.MatchString(part) || strings.HasSuffix(part, ".") || strings.HasSuffix(part, ".lock") {
				return Connection{}, Denied
			}
		}
		var repo struct {
			ID                 int64
			Name               string `json:"full_name"`
			Issues             bool   `json:"has_issues"`
			Archived, Disabled bool
			Private            *bool
			Owner              struct{ ID int64 }
		}
		if err := c.call(ctx, "GET", "", nil, &repo, false); err != nil {
			return Connection{}, err
		}
		if repo.ID < 1 || repo.Name != b.Scope || !repo.Issues || repo.Archived || repo.Disabled || c.PublicRead && (repo.Private == nil || *repo.Private) {
			return Connection{}, Denied
		}
		if l := c.GitHubOnly; l != nil {
			if repo.Private == nil || !*repo.Private || repo.Owner.ID != l.OwnerID || strconv.FormatInt(repo.ID, 10) != c.Target.ResourceID {
				return Connection{}, Denied
			}
		} else {
			var issues []json.RawMessage
			if err := c.call(ctx, "GET", "/issues?state=all&per_page=1", nil, &issues, false); err != nil {
				return Connection{}, err
			}
			if issues == nil || len(issues) > 1 {
				return Connection{}, Malformed
			}
		}
		var ref struct {
			Ref    string
			Object struct{ Type, SHA string }
		}
		if err := c.call(ctx, "GET", "/git/ref/heads/"+branch, nil, &ref, false); err != nil {
			return Connection{}, err
		}
		if ref.Ref != "refs/heads/"+branch || ref.Object.Type != "commit" || !domain.SHA(ref.Object.SHA) {
			return Connection{}, Denied
		}
		out.Resource = strconv.FormatInt(repo.ID, 10)
		out.Branch, out.Head = branch, ref.Object.SHA
		out.Capabilities = []string{"metadata", "issues", "contents"}
	case "jira":
		var p struct {
			ID, Key  string
			Archived bool
		}
		if err := c.call(ctx, "GET", "/project/"+b.Scope, nil, &p, false); err != nil {
			return Connection{}, err
		}
		if p.Key != b.Scope || p.Archived || !number.MatchString(p.ID) {
			return Connection{}, Denied
		}
		var permissions struct {
			Permissions map[string]struct {
				Allowed bool `json:"havePermission"`
			}
		}
		if err := c.call(ctx, "GET", "/mypermissions?projectId="+p.ID+"&permissions=BROWSE_PROJECTS", nil, &permissions, false); err != nil {
			return Connection{}, err
		}
		if !permissions.Permissions["BROWSE_PROJECTS"].Allowed {
			return Connection{}, Denied
		}
		out.Resource, out.Tenant = p.ID, b.Tenant
		out.Capabilities = []string{"browse_projects"}
		if c.Target.BoardID != "" {
			var board struct {
				ID       int64
				Location struct {
					ProjectID  int64
					ProjectKey string
				}
			}
			if err := c.call(ctx, "GET", "/rest/agile/1.0/board/"+c.Target.BoardID, nil, &board, false); err != nil {
				return Connection{}, err
			}
			if strconv.FormatInt(board.ID, 10) != c.Target.BoardID || board.Location.ProjectKey != b.Scope || strconv.FormatInt(board.Location.ProjectID, 10) != p.ID {
				return Connection{}, Denied
			}
			out.BoardID = c.Target.BoardID
			out.Capabilities = append(out.Capabilities, "board")
		}
	case "linear":
		var result struct {
			Data struct {
				Team struct {
					ID     string
					Issues struct{ Nodes []json.RawMessage }
				}
			}
			Errors []json.RawMessage
		}
		body := object{"query": "query ValidateTeam($id: String!) { team(id: $id) { id issues(first: 1) { nodes { id } } } }", "variables": object{"id": b.Scope}}
		if err := c.call(ctx, "POST", "", body, &result, false); err != nil {
			return Connection{}, err
		}
		if len(result.Errors) != 0 || result.Data.Team.ID != b.Scope || result.Data.Team.Issues.Nodes == nil || len(result.Data.Team.Issues.Nodes) > 1 {
			return Connection{}, Denied
		}
		out.Resource = b.Scope
		out.Capabilities = []string{"team", "issues"}
		if c.Target.ProjectID != "" {
			if err := c.linearProject(ctx); err != nil {
				return Connection{}, err
			}
			out.ProjectID = c.Target.ProjectID
			out.Capabilities = append(out.Capabilities, "project")
		}
	default:
		return Connection{}, Unsupported
	}
	return out, nil
}

// IssueDraft contains the exact public content shown at preview. The marker
// identifies a delivery without exposing a workspace, actor or ticket ID.
type IssueDraft struct {
	Title  string `json:"title"`
	Body   string `json:"body"`
	Marker string `json:"marker"`
}

func (d IssueDraft) Valid() bool {
	text := d.Title + "\n" + d.Body
	return len(d.Title) > 0 && len(d.Title) <= 240 && len(d.Body) > 0 && len(d.Body) <= 60000 &&
		strings.TrimSpace(d.Title) == d.Title && strings.TrimSpace(d.Body) == d.Body &&
		!strings.ContainsAny(d.Title, "\r\n") && !strings.ContainsAny(text, "@\x00\r") &&
		!strings.Contains(text, "<!--") && utf8.ValidString(text) && !domain.Sensitive([]byte(text)) && domain.Digest(d.Marker)
}
func (d IssueDraft) Content() string { return d.Body + "\n\n<!-- minka-issue " + d.Marker + " -->" }

type IssueReceipt struct {
	Provider          string `json:"provider,omitempty"`
	Tenant            string `json:"tenant,omitempty"`
	Resource          string `json:"resource_id,omitempty"`
	ProjectID         string `json:"project_id,omitempty"`
	DependenciesClear bool   `json:"dependencies_clear"`
	ID                string `json:"id"`
	Number            string `json:"number"`
	URL               string `json:"url"`
}

func (r IssueReceipt) Valid(scope string) bool {
	return number.MatchString(r.ID) && number.MatchString(r.Number) && r.URL == "https://github.com/"+scope+"/issues/"+r.Number
}

type issued struct {
	githubIssue
	User struct{ ID int64 }
}

func (c Client) validDelivery(d IssueDraft) bool {
	_, err := c.base()
	return err == nil && c.canPublish() && d.ValidFor(c.Binding.Provider)
}
func (c Client) match(d IssueDraft, i issued) (IssueReceipt, error) {
	base, err := c.base()
	num := strconv.FormatInt(i.Number, 10)
	if err != nil || i.User.ID != c.Binding.PublisherID || i.Title != d.Title || i.Body != d.Content() ||
		i.Repository != base || i.URL != "https://github.com/"+c.Binding.Scope+"/issues/"+num ||
		i.ID <= 0 || i.Number <= 0 || i.State != "open" || len(i.Pull) > 0 && string(i.Pull) != "null" {
		return IssueReceipt{}, domain.ErrUnknown
	}
	return IssueReceipt{ID: strconv.FormatInt(i.ID, 10), Number: num, URL: i.URL, DependenciesClear: i.Dependencies != nil && i.Dependencies.Blocked != nil && *i.Dependencies.Blocked == 0}, nil
}

// CreateIssue requires a caller-owned durable reservation. Never retry a POST
// after an ambiguous outcome. Identity and repository are checked first.
func (c Client) CreateIssue(ctx context.Context, d IssueDraft, pin Connection, reserve func() error) (IssueReceipt, error) {
	if reserve == nil || !c.validDelivery(d) || pin.Provider != c.Binding.Provider || pin.Scope != c.Binding.Scope || c.Target.ResourceID != "" && c.Target.ResourceID != pin.Resource {
		return IssueReceipt{}, Denied
	}
	if c.Binding.Provider != "github" {
		return c.createProjectIssue(ctx, d, pin, reserve)
	}
	if !number.MatchString(pin.Resource) || !domain.SHA(pin.Head) {
		return IssueReceipt{}, Denied
	}
	var who struct{ ID int64 }
	if err := c.exchange(ctx, "GET", "/user", nil, &who, "publisher"); err != nil {
		return IssueReceipt{}, err
	}
	if who.ID != c.Binding.PublisherID {
		return IssueReceipt{}, Denied
	}
	fresh, err := c.Probe(ctx, pin.Branch)
	if err != nil {
		return IssueReceipt{}, err
	}
	if fresh.Resource != pin.Resource || fresh.Head != pin.Head {
		return IssueReceipt{}, domain.ErrStale
	}
	if err = reserve(); err != nil {
		return IssueReceipt{}, err
	}
	var i issued
	if err = c.exchange(ctx, "POST", "/issues", object{"title": d.Title, "body": d.Content()}, &i, "create"); err != nil {
		return IssueReceipt{}, err
	}
	return c.match(d, i)
}

// InspectIssue is deliberately read-only. Failure to locate a unique receipt
// in the bounded window is not proof that a previous write failed.
func (c Client) InspectIssue(ctx context.Context, d IssueDraft) (IssueReceipt, error) {
	if !c.validDelivery(d) {
		return IssueReceipt{}, Denied
	}
	if c.Binding.Provider != "github" {
		return c.inspectProjectIssue(ctx, d)
	}
	var matched IssueReceipt
	for page := 1; page <= 5; page++ {
		var list []issued
		path := "/issues?state=all&sort=created&direction=desc&per_page=100&page=" + strconv.Itoa(page)
		if err := c.call(ctx, "GET", path, nil, &list, false); err != nil {
			return IssueReceipt{}, err
		}
		if list == nil || len(list) > 100 {
			return IssueReceipt{}, Malformed
		}
		for _, i := range list {
			if i.User.ID != c.Binding.PublisherID || !strings.Contains(i.Body, d.Marker) {
				continue
			}
			receipt, e := c.match(d, i)
			if e != nil || matched.ID != "" {
				return IssueReceipt{}, domain.ErrUnknown
			}
			matched = receipt
		}
		if len(list) < 100 {
			break
		}
	}
	if matched.ID == "" {
		return IssueReceipt{}, domain.ErrUnknown
	}
	return matched, nil
}
