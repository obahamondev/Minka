package tracker

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/obahamondev/Minka/internal/domain"
	"slices"
	"strconv"
	"strings"
	"time"
)

type githubIssue struct {
	ID                 int64
	Number             int64
	Title, Body, State string
	Repository         string          `json:"repository_url"`
	URL                string          `json:"html_url"`
	Updated            time.Time       `json:"updated_at"`
	Pull               json.RawMessage `json:"pull_request"`
	Labels             []struct{ Name string }
	Assignee           *struct{ Login string }
	Dependencies       *struct {
		Blocked *int `json:"blocked_by"`
	} `json:"issue_dependencies_summary"`
}

func (c Client) githubItem(ctx context.Context, v githubIssue) (domain.Item, error) {
	if len(v.Pull) > 0 && string(v.Pull) != "null" {
		return domain.Item{}, Unsupported
	}
	base, e := c.base()
	if e != nil || v.Repository != base || v.Number < 1 || v.ID < 1 {
		return domain.Item{}, Denied
	}
	i := domain.Item{Ref: domain.Ref{Binding: c.Binding.ID, Native: strconv.FormatInt(v.ID, 10)}, Project: c.Binding.Project, External: strconv.FormatInt(v.Number, 10), Title: v.Title, Body: v.Body, SourceState: v.State, State: "unknown", Updated: v.Updated, URL: v.URL}
	if i.URL != "https://github.com/"+c.Binding.Scope+"/issues/"+i.External {
		return i, Denied
	}
	if v.Assignee != nil {
		i.Assignee = v.Assignee.Login
	}
	for _, label := range v.Labels {
		i.Labels = append(i.Labels, label.Name)
		if label.Name == c.Binding.Ready && v.State == "open" {
			i.State = "ready"
			i.Dispatchable = true
		}
	}
	if v.State == "closed" {
		i.State = "closed"
	}
	if v.Dependencies != nil && v.Dependencies.Blocked != nil && *v.Dependencies.Blocked == 0 {
		i.DependenciesKnown = true
	}
	if !i.DependenciesKnown && i.Dispatchable && c.GitHubOnly == nil {
		var deps []githubIssue
		if e = c.call(ctx, "GET", "/issues/"+i.External+"/dependencies/blocked_by?per_page=100", nil, &deps, false); e != nil {
			if !errors.Is(e, NotFound) && !errors.Is(e, Denied) {
				return i, e
			}
		} else {
			i.DependenciesKnown = len(deps) < 100 && (v.Dependencies == nil || v.Dependencies.Blocked != nil && len(deps) == *v.Dependencies.Blocked)
			for _, d := range deps {
				if d.Repository != base || d.ID <= 0 {
					i.DependenciesKnown = false
					continue
				}
				if d.State != "closed" {
					i.BlockedBy = append(i.BlockedBy, domain.Ref{Binding: i.Binding, Native: strconv.FormatInt(d.ID, 10)})
				}
			}
		}
	}
	slices.Sort(i.Labels)
	slices.SortFunc(i.BlockedBy, func(a, b domain.Ref) int { return strings.Compare(a.Native, b.Native) })
	i.Revision = i.ContentRevision()
	return i, i.Validate()
}
func (c Client) githubPage(ctx context.Context, cursor string) (Page, error) {
	if cursor == "" {
		cursor = "1"
	}
	n, e := strconv.Atoi(cursor)
	if e != nil || n <= 0 || n > 10000 {
		return Page{}, Malformed
	}
	var issues []githubIssue
	if e = c.call(ctx, "GET", "/issues?state=all&sort=updated&direction=desc&per_page=50&page="+strconv.Itoa(n), nil, &issues, false); e != nil {
		return Page{}, e
	}
	if issues == nil || len(issues) > 50 {
		return Page{}, Malformed
	}
	var page Page
	for _, v := range issues {
		i, e := c.githubItem(ctx, v)
		if errors.Is(e, Unsupported) {
			continue
		}
		if e != nil {
			return Page{}, e
		}
		page.Items = append(page.Items, i)
	}
	if len(issues) == 50 {
		page.Next = strconv.Itoa(n + 1)
	}
	return page, nil
}
