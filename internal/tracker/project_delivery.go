package tracker

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/obahamondev/Minka/internal/domain"
)

const linearPublisherQuery = "query CheckPublisher($project:String!){viewer{id active} " + linearProjectSelection + "}"
const linearCreateMutation = "mutation Publish($input:IssueCreateInput!){issueCreate(input:$input){success issue{id}}}"

func (c Client) jiraPermissions() string {
	return "/mypermissions?projectId=" + c.Target.ResourceID + "&permissions=BROWSE_PROJECTS,CREATE_ISSUES"
}
func (c Client) jiraProject() string { return "/project/" + c.Binding.Scope + "?expand=issueTypes" }

// Only the prospective publisher identity and intended destination are read
// with the publishing reference. Issue searches and readback use the reader.
func (c Client) checkPublisher(ctx context.Context) error {
	if c.Binding.Provider == "linear" {
		var r struct {
			Data struct {
				Viewer struct {
					ID     string
					Active bool
				}
				Project linearProjectRef
			}
			Errors []json.RawMessage
		}
		q := object{"query": linearPublisherQuery, "variables": object{"project": c.Target.ProjectID}}
		if e := c.exchange(ctx, "POST", "", q, &r, "publisher"); e != nil {
			return e
		}
		if len(r.Errors) > 0 || !r.Data.Viewer.Active || r.Data.Viewer.ID != c.Target.PublisherSubject || !r.Data.Project.matches(c) {
			return Denied
		}
		return nil
	}
	var who struct {
		AccountID string
		Active    bool
	}
	if err := c.exchange(ctx, "GET", "/myself", nil, &who, "publisher"); err != nil {
		return err
	}
	if !who.Active || who.AccountID != c.Target.PublisherSubject {
		return Denied
	}
	var project struct {
		ID, Key    string
		Archived   bool
		IssueTypes []struct {
			ID      string
			Subtask bool
		}
	}
	if err := c.exchange(ctx, "GET", c.jiraProject(), nil, &project, "publisher"); err != nil {
		return err
	}
	if project.ID != c.Target.ResourceID || project.Key != c.Binding.Scope || project.Archived {
		return Denied
	}
	allowed := false
	for _, kind := range project.IssueTypes {
		if kind.ID == c.Target.IssueTypeID && !kind.Subtask {
			allowed = true
		}
	}
	if !allowed {
		return Denied
	}
	var p struct {
		Permissions map[string]struct {
			Allowed bool `json:"havePermission"`
		}
	}
	if err := c.exchange(ctx, "GET", c.jiraPermissions(), nil, &p, "publisher"); err != nil {
		return err
	}
	if !p.Permissions["BROWSE_PROJECTS"].Allowed || !p.Permissions["CREATE_ISSUES"].Allowed {
		return Denied
	}
	return nil
}

func jiraDescription(text string) adf {
	doc := adf{Type: "doc", Version: 1}
	for _, line := range strings.Split(text, "\n") {
		p := adf{Type: "paragraph"}
		if line != "" {
			p.Content = []adf{{Type: "text", Text: line}}
		}
		doc.Content = append(doc.Content, p)
	}
	return doc
}

// Match the approved plain paragraphs. Rich links, extra nodes and mentions
// are edits, even when flattening the document would yield identical text.
func (a adf) exactText() (string, bool) {
	if a.Type != "doc" || a.Version != 1 || a.Text != "" || len(a.Marks) > 0 || len(a.Content) == 0 {
		return "", false
	}
	var b strings.Builder
	for i, p := range a.Content {
		if p.Type != "paragraph" || p.Text != "" || len(p.Marks) > 0 {
			return "", false
		}
		if i != 0 {
			b.WriteByte('\n')
		}
		for _, text := range p.Content {
			if text.Type != "text" || len(text.Content) > 0 || len(text.Marks) > 0 {
				return "", false
			}
			b.WriteString(text.Text)
		}
	}
	return b.String(), true
}

func (c Client) createProjectIssue(ctx context.Context, d IssueDraft, pin Connection, reserve func() error) (IssueReceipt, error) {
	if e := c.checkPublisher(ctx); e != nil {
		return IssueReceipt{}, e
	}
	fresh, e := c.Probe(ctx, pin.Branch)
	if e != nil {
		return IssueReceipt{}, e
	}
	if domain.Key(fresh) != domain.Key(pin) {
		return IssueReceipt{}, domain.ErrStale
	}
	if e = reserve(); e != nil {
		return IssueReceipt{}, e
	}
	if c.Binding.Provider == "jira" {
		payload := object{"fields": object{"project": object{"id": pin.Resource}, "issuetype": object{"id": c.Target.IssueTypeID}, "summary": d.Title, "description": jiraDescription(d.ContentFor("jira"))}}
		var sent struct{ ID, Key, Self string }
		if e = c.exchange(ctx, "POST", "/issue", payload, &sent, "create"); e != nil {
			return IssueReceipt{}, e
		}
		base, _ := c.base()
		if !number.MatchString(sent.ID) || !jiraKey(pin.Scope, sent.Key) || sent.Self != base+"/issue/"+sent.ID {
			return IssueReceipt{}, domain.ErrUnknown
		}
		var issue jiraIssue
		path := "/issue/" + sent.ID + "?fields=project,summary,description,status,issuetype,creator,issuelinks"
		if e = c.call(ctx, "GET", path, nil, &issue, false); e != nil {
			return IssueReceipt{}, e
		}
		if issue.ID != sent.ID || issue.Key != sent.Key {
			return IssueReceipt{}, domain.ErrUnknown
		}
		return c.matchProjectIssue(d, issue)
	}
	input := object{"teamId": pin.Scope, "projectId": pin.ProjectID, "title": d.Title, "description": d.ContentFor("linear")}
	var sent struct {
		Errors []json.RawMessage
		Data   struct {
			IssueCreate struct {
				Success bool
				Issue   struct{ ID string }
			}
		}
	}
	if e = c.exchange(ctx, "POST", "", object{"query": linearCreateMutation, "variables": object{"input": input}}, &sent, "create"); e != nil {
		return IssueReceipt{}, e
	}
	id := sent.Data.IssueCreate.Issue.ID
	if len(sent.Errors) > 0 || !sent.Data.IssueCreate.Success || !atom.MatchString(id) {
		return IssueReceipt{}, domain.ErrUnknown
	}
	var r graphResponse
	body := object{"query": "query ReadReceipt($id:String!){issue(id:$id){" + c.linearSelection(true) + "}}", "variables": object{"id": id}}
	if e = c.call(ctx, "POST", "", body, &r, false); e != nil {
		return IssueReceipt{}, e
	}
	if len(r.Errors) > 0 || r.Data.Issue.ID != id {
		return IssueReceipt{}, domain.ErrUnknown
	}
	return c.matchProjectIssue(d, r.Data.Issue)
}

func (c Client) matchProjectIssue(d IssueDraft, raw any) (IssueReceipt, error) {
	b := c.Binding
	t := c.Target
	out := IssueReceipt{Provider: b.Provider, Tenant: b.Tenant, Resource: t.ResourceID, ProjectID: t.ProjectID}
	switch i := raw.(type) {
	case jiraIssue:
		f := i.Fields
		text, ok := f.Description.exactText()
		if !ok || text != d.ContentFor("jira") || f.Summary != d.Title || f.Creator.AccountID != t.PublisherSubject || f.Project.ID != t.ResourceID ||
			f.Project.Key != b.Scope || f.IssueType.ID != t.IssueTypeID || f.Status.ID == "" || f.Status.StatusCategory.Key == "" || f.Status.StatusCategory.Key == "done" {
			return IssueReceipt{}, domain.ErrUnknown
		}
		out.ID, out.Number, out.URL = i.ID, i.Key, "https://"+b.Tenant+".atlassian.net/browse/"+i.Key
		out.DependenciesClear = f.IssueLinks != nil && len(f.IssueLinks) == 0
	case linearIssue:
		if i.Creator.ID != t.PublisherSubject || i.Title != d.Title || i.Description != d.ContentFor("linear") || i.Team.ID != b.Scope || i.Project.ID != t.ProjectID ||
			i.State.Type == "" || i.State.Type == "completed" || i.State.Type == "canceled" || i.State.Type == "duplicate" {
			return IssueReceipt{}, domain.ErrUnknown
		}
		out.ID, out.Number, out.URL = i.ID, i.Identifier, linearURL(i.URL, i.Identifier)
		more := i.InverseRelations.PageInfo.HasNextPage
		out.DependenciesClear = i.InverseRelations.Nodes != nil && len(i.InverseRelations.Nodes) == 0 && more != nil && !*more
	default:
		return IssueReceipt{}, domain.ErrUnknown
	}
	if !out.Matches(b, t) {
		return IssueReceipt{}, domain.ErrUnknown
	}
	return out, nil
}

// A lost reply can only be resolved by a single exact, unedited match. This
// bounded search has no write path, even if the provider returns no results.
func (c Client) inspectProjectIssue(ctx context.Context, d IssueDraft) (IssueReceipt, error) {
	var match IssueReceipt
	visit := func(raw any, author, text string) error {
		if author != c.Target.PublisherSubject || !strings.Contains(text, d.Marker) {
			return nil
		}
		if match.ID != "" {
			return domain.ErrUnknown
		}
		var err error
		match, err = c.matchProjectIssue(d, raw)
		return err
	}
	cursor := ""
	for range 5 {
		if c.Binding.Provider == "jira" {
			list, next, e := c.jiraPage(ctx, cursor, true)
			if e != nil {
				return IssueReceipt{}, e
			}
			for _, i := range list {
				if err := visit(i, i.Fields.Creator.AccountID, i.Fields.Description.plain()); err != nil {
					return IssueReceipt{}, err
				}
			}
			cursor = next
		} else {
			list, next, e := c.linearPage(ctx, cursor, true)
			if e != nil {
				return IssueReceipt{}, e
			}
			for _, i := range list {
				if err := visit(i, i.Creator.ID, i.Description); err != nil {
					return IssueReceipt{}, err
				}
			}
			cursor = next
		}
		if cursor == "" {
			break
		}
	}
	if match.ID == "" {
		return IssueReceipt{}, domain.ErrUnknown
	}
	return match, nil
}
