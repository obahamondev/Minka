package tracker

import (
	"context"
	"encoding/json"
	"github.com/obahamondev/Minka/internal/domain"
	"strings"
	"time"
)

type richText struct {
	Plain string `json:"plain_text"`
}
type notionPage struct {
	ID, URL  string
	Archived bool
	Parent   struct {
		Source string `json:"data_source_id"`
	}
	Updated    time.Time `json:"last_edited_time"`
	Properties map[string]struct {
		Title          []richText
		Rich           []richText `json:"rich_text"`
		Status, Select struct{ Name string }
		Relation       []struct{ ID string }
		More           bool `json:"has_more"`
	}
}
type adf struct {
	Text    string
	Content []adf
}

func (a adf) plain() string {
	var b strings.Builder
	b.WriteString(a.Text)
	for _, c := range a.Content {
		b.WriteString(c.plain())
		if len(c.Content) > 0 {
			b.WriteString("\n")
		}
	}
	return strings.TrimSpace(b.String())
}

type jiraIssue struct {
	ID, Key string
	Fields  struct {
		Summary, Updated string
		Project          struct{ Key string }
		Description      adf
		Status           struct {
			ID             string
			StatusCategory struct{ Key string }
		}
		IssueLinks []struct {
			Type                      struct{ Inward, Outward string }
			InwardIssue, OutwardIssue *struct {
				ID, Key string
				Fields  struct {
					Status struct{ StatusCategory struct{ Key string } }
				}
			}
		}
	}
}
type linearIssue struct {
	ID, Identifier, Title, Description, URL string
	UpdatedAt                               time.Time
	Team                                    struct{ ID string }
	State                                   struct{ ID, Type string }
	Parent                                  *struct{ ID string }
	InverseRelations                        struct {
		Nodes []struct {
			Type  string
			Issue struct {
				ID    string
				Team  struct{ ID string }
				State struct{ Type string }
			}
		}
		PageInfo struct{ HasNextPage bool }
	}
}

const selection = `id identifier title description url updatedAt team{id} state{id type} parent{id} inverseRelations(first:50){nodes{type issue{id team{id} state{type}}} pageInfo{hasNextPage}}`

type graphResponse struct {
	Errors []json.RawMessage
	Data   struct {
		Issue  linearIssue
		Issues struct {
			Nodes    []linearIssue
			PageInfo struct {
				HasNextPage bool
				EndCursor   string
			}
		}
	}
}

func (c Client) normalize(raw any) (domain.Item, error) {
	b := c.Binding
	i := domain.Item{Ref: domain.Ref{Binding: b.ID}, Project: b.Project, State: "unknown"}
	closed := false
	switch v := raw.(type) {
	case jiraIssue:
		f := v.Fields
		if f.Project.Key != b.Scope {
			return i, Denied
		}
		i.Native = v.ID
		i.External = v.Key
		i.Title = f.Summary
		i.Body = f.Description.plain()
		i.SourceState = f.Status.ID
		i.URL = "https://" + b.Tenant + ".atlassian.net/browse/" + v.Key
		i.Updated, _ = time.Parse("2006-01-02T15:04:05.000-0700", f.Updated)
		if i.Updated.IsZero() {
			i.Updated, _ = time.Parse(time.RFC3339Nano, f.Updated)
		}
		closed = f.Status.StatusCategory.Key == "done"
		i.DependenciesKnown = f.IssueLinks != nil
		for _, l := range f.IssueLinks {
			d := l.InwardIssue
			direction := l.Type.Inward
			if l.OutwardIssue != nil {
				d = l.OutwardIssue
				direction = l.Type.Outward
			}
			if !strings.EqualFold(direction, b.DependencyProperty) && !(b.DependencyProperty == "" && strings.EqualFold(direction, "is blocked by")) {
				continue
			}
			if d == nil || !strings.HasPrefix(d.Key, b.Scope+"-") {
				i.DependenciesKnown = false
				continue
			}
			if d.Fields.Status.StatusCategory.Key != "done" {
				i.BlockedBy = append(i.BlockedBy, domain.Ref{Binding: b.ID, Native: d.ID})
			}
		}
	case linearIssue:
		if v.Team.ID != b.Scope {
			return i, Denied
		}
		i.Native = v.ID
		i.External = v.Identifier
		i.Title = v.Title
		i.Body = v.Description
		i.SourceState = v.State.ID
		i.URL = v.URL
		i.Updated = v.UpdatedAt
		closed = v.State.Type == "canceled" || v.State.Type == "completed"
		i.DependenciesKnown = v.InverseRelations.Nodes != nil && !v.InverseRelations.PageInfo.HasNextPage
		for _, rel := range v.InverseRelations.Nodes {
			if rel.Type != "blocks" {
				continue
			}
			d := rel.Issue
			if d.Team.ID != b.Scope {
				i.DependenciesKnown = false
				continue
			}
			if d.State.Type != "completed" {
				i.BlockedBy = append(i.BlockedBy, domain.Ref{Binding: b.ID, Native: d.ID})
			}
		}
	case notionPage:
		if v.Parent.Source != b.Scope {
			return i, Denied
		}
		i.Native = v.ID
		i.External = v.ID
		i.URL = v.URL
		i.Updated = v.Updated
		closed = v.Archived
		for _, x := range v.Properties[b.TitleProperty].Title {
			i.Title += x.Plain
		}
		for _, x := range v.Properties[b.BodyProperty].Rich {
			i.Body += x.Plain
		}
		st := v.Properties[b.StatusProperty]
		i.SourceState = st.Status.Name
		if i.SourceState == "" {
			i.SourceState = st.Select.Name
		}
		i.DependenciesKnown = b.InternalDependencies
		if b.DependencyProperty != "" {
			deps := v.Properties[b.DependencyProperty]
			i.DependenciesKnown = deps.Relation != nil && !deps.More
			for _, ref := range deps.Relation {
				i.BlockedBy = append(i.BlockedBy, domain.Ref{Binding: b.ID, Native: ref.ID})
			}
		}
	default:
		return i, Unsupported
	}
	i.Revision = i.Updated.UTC().Format(time.RFC3339Nano)
	if closed {
		i.State = "closed"
	} else if i.SourceState == b.Ready {
		i.State = "ready"
		i.Dispatchable = true
	}
	return i, i.Validate()
}
func (c Client) byID(ctx context.Context, id string) (domain.Item, error) {
	if !atom.MatchString(id) {
		return domain.Item{}, Denied
	}
	var v any
	switch c.Binding.Provider {
	case "notion":
		var page notionPage
		if e := c.call(ctx, "GET", "/pages/"+id, nil, &page, false); e != nil {
			return domain.Item{}, e
		}
		v = page
	case "jira":
		var issue jiraIssue
		if e := c.call(ctx, "GET", "/issue/"+id, nil, &issue, false); e != nil {
			return domain.Item{}, e
		}
		v = issue
	case "linear":
		var r graphResponse
		if e := c.call(ctx, "POST", "", object{"query": "query One($id:String!){issue(id:$id){" + selection + "}}", "variables": object{"id": id}}, &r, false); e != nil {
			return domain.Item{}, e
		}
		if len(r.Errors) > 0 {
			return domain.Item{}, Transient
		}
		v = r.Data.Issue
	default:
		return domain.Item{}, Unsupported
	}
	i, e := c.normalize(v)
	if e == nil && i.Native != id {
		return domain.Item{}, Denied
	}
	return i, e
}
func (c Client) otherPage(ctx context.Context, cursor string) (Page, error) {
	var page Page
	var items []any
	switch c.Binding.Provider {
	case "jira":
		body := object{"jql": "project = " + c.Binding.Scope + " ORDER BY updated DESC", "maxResults": 50, "fields": []string{"project", "summary", "updated", "description", "status", "issuelinks"}}
		if cursor != "" {
			body["nextPageToken"] = cursor
		}
		var r struct {
			Issues        []jiraIssue
			NextPageToken string
		}
		if e := c.call(ctx, "POST", "/search/jql", body, &r, false); e != nil {
			return page, e
		}
		for _, x := range r.Issues {
			items = append(items, x)
		}
		page.Next = r.NextPageToken
	case "notion":
		body := object{"page_size": 50}
		if cursor != "" {
			body["start_cursor"] = cursor
		}
		var r struct {
			Results []notionPage
			Next    string `json:"next_cursor"`
		}
		if e := c.call(ctx, "POST", "/data_sources/"+c.Binding.Scope+"/query", body, &r, false); e != nil {
			return page, e
		}
		for _, x := range r.Results {
			items = append(items, x)
		}
		page.Next = r.Next
	case "linear":
		vars := object{"team": c.Binding.Scope}
		if cursor != "" {
			vars["after"] = cursor
		}
		query := "query Poll($team:ID!,$after:String){issues(first:50,after:$after,filter:{team:{id:{eq:$team}}}){nodes{" + selection + "} pageInfo{hasNextPage endCursor}}}"
		var r graphResponse
		if e := c.call(ctx, "POST", "", object{"query": query, "variables": vars}, &r, false); e != nil {
			return page, e
		}
		if len(r.Errors) > 0 {
			return page, Transient
		}
		for _, x := range r.Data.Issues.Nodes {
			items = append(items, x)
		}
		if r.Data.Issues.PageInfo.HasNextPage {
			page.Next = r.Data.Issues.PageInfo.EndCursor
		}
	default:
		return page, Unsupported
	}
	for _, v := range items {
		i, e := c.normalize(v)
		if e != nil {
			return Page{}, e
		}
		page.Items = append(page.Items, i)
	}
	return page, nil
}
