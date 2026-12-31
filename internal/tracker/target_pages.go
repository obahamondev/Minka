package tracker

import (
	"context"
	"net/url"
	"strings"

	"github.com/obahamondev/Minka/internal/domain"
)

func validNext(cursor, next string) bool {
	return next == "" || len(next) <= 1024 && next != cursor && !strings.ContainsAny(next, "\x00\r\n") && !domain.Sensitive([]byte(next))
}

// A Jira board is an additional filter over a project. Creation and recovery
// use the project because board filters can exclude newly created issues.
func (c Client) jiraPage(ctx context.Context, cursor string, recovering bool) ([]jiraIssue, string, error) {
	var out struct {
		Issues        []jiraIssue
		NextPageToken string
		IsLast        *bool
	}
	fields := []string{"project", "summary", "updated", "description", "status", "issuelinks"}
	order := "updated"
	if recovering {
		fields = append(fields, "creator", "issuetype")
		order = "created"
	}
	jql := "project = " + c.Binding.Scope + " ORDER BY " + order + " DESC"
	var err error
	if c.Target.BoardID != "" && !recovering {
		q := url.Values{"jql": {jql}, "maxResults": {"50"}, "fields": {strings.Join(fields, ",")}}
		if cursor != "" {
			q.Set("nextPageToken", cursor)
		}
		err = c.call(ctx, "GET", "/rest/software/1.0/board/"+c.Target.BoardID+"/issue?"+q.Encode(), nil, &out, false)
	} else {
		body := object{"jql": jql, "maxResults": 50, "fields": fields}
		if cursor != "" {
			body["nextPageToken"] = cursor
		}
		err = c.call(ctx, "POST", "/search/jql", body, &out, false)
	}
	if err != nil {
		return nil, "", err
	}
	if out.Issues == nil || len(out.Issues) > 50 || !validNext(cursor, out.NextPageToken) ||
		out.IsLast != nil && *out.IsLast != (out.NextPageToken == "") {
		return nil, "", Malformed
	}
	return out.Issues, out.NextPageToken, nil
}

func (c Client) linearSelection(recovering bool) string {
	s := selection
	if c.Target.ProjectID != "" {
		s += " project{id}"
	}
	if recovering {
		s += " creator{id}"
	}
	return s
}
func (c Client) linearPage(ctx context.Context, cursor string, recovering bool) ([]linearIssue, string, error) {
	vars := object{"team": c.Binding.Scope}
	if cursor != "" {
		vars["after"] = cursor
	}
	parameters := "$team:ID!,$after:String"
	filter := "team:{id:{eq:$team}}"
	if c.Target.ProjectID != "" {
		parameters += ",$project:ID!"
		filter += ",project:{id:{eq:$project}}"
		vars["project"] = c.Target.ProjectID
	}
	query := "query Poll(" + parameters + "){issues(first:50,after:$after,filter:{" + filter + "}){nodes{" + c.linearSelection(recovering) + "} pageInfo{hasNextPage endCursor}}}"
	var r graphResponse
	if e := c.call(ctx, "POST", "", object{"query": query, "variables": vars}, &r, false); e != nil {
		return nil, "", e
	}
	if len(r.Errors) > 0 {
		return nil, "", Transient
	}
	issues := r.Data.Issues
	if issues.Nodes == nil || len(issues.Nodes) > 50 {
		return nil, "", Malformed
	}
	next := ""
	more := issues.PageInfo.HasNextPage
	if more == nil && c.Target.ResourceID != "" {
		return nil, "", Malformed
	}
	if more != nil && *more {
		next = issues.PageInfo.EndCursor
		if next == "" || !validNext(cursor, next) {
			return nil, "", Malformed
		}
	}
	return issues.Nodes, next, nil
}
