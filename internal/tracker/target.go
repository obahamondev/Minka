package tracker

import (
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"strings"

	"github.com/obahamondev/Minka/internal/domain"
)

// Target pins optional console controls without changing existing CLI binding hashes.
// An empty target retains the original read-only adapter's scope.
type Target struct {
	ResourceID       string
	BoardID          string
	ProjectID        string
	IssueTypeID      string
	PublisherSubject string
}

var (
	linearKey   = regexp.MustCompile("^[A-Za-z][A-Za-z0-9_-]{0,48}-[1-9][0-9]{0,18}$")
	accountID   = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9_:-]{0,127}$")
	tenantLabel = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$")
)

func (t Target) ValidFor(b Binding) bool {
	if t == (Target{}) {
		return true
	}
	switch b.Provider {
	case "github":
		return number.MatchString(t.ResourceID) && t == (Target{ResourceID: t.ResourceID})
	case "jira":
		return tenantLabel.MatchString(b.Tenant) && number.MatchString(t.ResourceID) && t.ProjectID == "" &&
			(t.BoardID == "" || number.MatchString(t.BoardID)) && b.PublisherID == 0 &&
			(t.PublisherSubject == "" && t.IssueTypeID == "" || accountID.MatchString(t.PublisherSubject) && number.MatchString(t.IssueTypeID))
	case "linear":
		return t.ResourceID == b.Scope && atom.MatchString(t.ResourceID) && t.BoardID == "" && t.IssueTypeID == "" &&
			(t.ProjectID == "" || atom.MatchString(t.ProjectID)) && b.PublisherID == 0 &&
			(t.PublisherSubject == "" || t.ProjectID != "" && atom.MatchString(t.PublisherSubject))
	}
	return false
}

func (c Client) canPublish() bool {
	if c.GitHubOnly != nil || c.PublicRead || c.Credentials == nil || c.Binding.AllowComments || !c.Target.ValidFor(c.Binding) {
		return false
	}
	switch c.Binding.Provider {
	case "github":
		return c.Binding.PublisherID > 0
	case "jira", "linear":
		return c.Target.PublisherSubject != ""
	}
	return false
}

func (c Client) publisherRead(method, path string, body any) bool {
	if c.Binding.Provider == "linear" {
		v, ok := body.(object)
		return ok && method == "POST" && path == "" && v["query"] == linearPublisherQuery
	}
	if method != "GET" || body != nil {
		return false
	}
	switch c.Binding.Provider {
	case "github":
		return path == "/user"
	case "jira":
		return path == "/myself" || path == c.jiraPermissions() || path == c.jiraProject()
	}
	return false
}
func (c Client) createRequest(method, path string, body any) bool {
	if method != "POST" || body == nil {
		return false
	}
	switch c.Binding.Provider {
	case "github":
		return path == "/issues"
	case "jira":
		return path == "/issue"
	case "linear":
		v, ok := body.(object)
		return ok && path == "" && v["query"] == linearCreateMutation
	}
	return false
}

type linearProjectRef struct {
	ID    string
	Teams struct{ Nodes []struct{ ID string } }
}

func (p linearProjectRef) matches(c Client) bool {
	if p.ID != c.Target.ProjectID {
		return false
	}
	for _, t := range p.Teams.Nodes {
		if t.ID == c.Binding.Scope {
			return true
		}
	}
	return false
}

const linearProjectSelection = "project(id:$project){id teams(first:50){nodes{id}}}"

func (c Client) linearProject(ctx context.Context) error {
	var result struct {
		Data   struct{ Project linearProjectRef }
		Errors []json.RawMessage
	}
	q := object{"query": "query ValidateProject($project:String!){" + linearProjectSelection + "}", "variables": object{"project": c.Target.ProjectID}}
	if err := c.call(ctx, "POST", "", q, &result, false); err != nil {
		return err
	}
	if len(result.Errors) > 0 || !result.Data.Project.matches(c) {
		return Denied
	}
	return nil
}

func jiraKey(scope, key string) bool {
	n, ok := strings.CutPrefix(key, scope+"-")
	return ok && number.MatchString(n)
}

// Keep Linear's stable key, without exposing the title slug in persisted links.
func linearURL(raw, key string) string {
	u, err := url.Parse(raw)
	if err != nil || !linearKey.MatchString(key) || u.Scheme != "https" || u.Host != "linear.app" || u.User != nil || u.ForceQuery || u.RawQuery != "" || strings.Contains(raw, "#") || !strings.HasPrefix(raw, "https://linear.app/") {
		return ""
	}
	parts := strings.Split(strings.TrimPrefix(u.EscapedPath(), "/"), "/")
	if len(parts) < 3 || len(parts) > 4 || !atom.MatchString(parts[0]) || parts[1] != "issue" || parts[2] != key {
		return ""
	}
	return "https://linear.app/" + parts[0] + "/issue/" + key
}

func (d IssueDraft) ContentFor(provider string) string {
	if provider == "github" {
		return d.Content()
	}
	return d.Body + "\n\nMinka delivery " + d.Marker
}
func (d IssueDraft) ValidFor(provider string) bool {
	return d.Valid() && (provider == "github" || (provider == "jira" || provider == "linear") && len(d.ContentFor(provider)) <= 30000 && !strings.Contains(d.Body, "Minka delivery sha256:"))
}

func (r IssueReceipt) ValidFor(provider, scope string) bool {
	switch provider {
	case "github":
		return (r.Provider == "" || r.Provider == provider) && r.Tenant == "" && r.ProjectID == "" && r.Resource == "" && r.Valid(scope)
	case "jira":
		return r.Provider == provider && number.MatchString(r.Resource) && number.MatchString(r.ID) && tenantLabel.MatchString(r.Tenant) && r.ProjectID == "" && jiraKey(scope, r.Number) && r.URL == "https://"+r.Tenant+".atlassian.net/browse/"+r.Number
	case "linear":
		return r.Provider == provider && r.Resource == scope && r.Tenant == "" && (r.ProjectID == "" || atom.MatchString(r.ProjectID)) && atom.MatchString(r.ID) && r.URL != "" && linearURL(r.URL, r.Number) == r.URL
	}
	return false
}

func (r IssueReceipt) Matches(b Binding, t Target) bool {
	return r.ValidFor(b.Provider, b.Scope) && (b.Provider == "github" || r.Resource == t.ResourceID && r.Tenant == b.Tenant && r.ProjectID == t.ProjectID)
}

// Preserve historical GitHub keys. Jira numeric IDs are tenant-local.
func (r IssueReceipt) StorageID() string {
	switch r.Provider {
	case "jira", "linear":
		return domain.Key("tracker.issue.v1", r.Provider, r.Tenant, r.ID)
	}
	return r.ID
}
