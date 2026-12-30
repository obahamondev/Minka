package tracker

import (
	"context"
	"strconv"

	"github.com/obahamondev/Minka/internal/domain"
)

// GitHubIssueLimit is a restriction on an existing read grant. GitHub's token
// permissions are repository-wide. Only Minka enforces the one-issue boundary.
type GitHubIssueLimit struct {
	OwnerID int64 `json:"owner_id"`
	Number  int64 `json:"number"`
	ID      int64 `json:"id"`
	Issued  int64 `json:"issued"`
	Until   int64 `json:"until"`
}

func (l GitHubIssueLimit) Valid() bool {
	return l.OwnerID > 0 && l.Number > 0 && l.ID > 0 && l.Issued > 0 && l.Until > l.Issued && l.Until-l.Issued <= 3600
}
func (l GitHubIssueLimit) Active(now int64) bool {
	return l.Valid() && l.Issued <= now && now < l.Until
}
func (l GitHubIssueLimit) Matches(id, number string) bool {
	return id == strconv.FormatInt(l.ID, 10) && number == strconv.FormatInt(l.Number, 10)
}

// GitHubReader takes the branch and commit from the pinned project, never
// from the browser. No search, pagination, dependencies or mutable endpoints.
type GitHubReader struct {
	GitHubIssueLimit
	Branch, Head string
}

func (c Client) permitsRead(method, path string, body any, scope string) bool {
	l := c.GitHubOnly
	return c.exactRead && c.Binding.Provider == "github" && !c.PublicRead && c.Binding.PublisherID == 0 &&
		!c.Binding.AllowComments && l.Active(c.now().Unix()) &&
		scope == "read" && method == "GET" && body == nil &&
		(path == "" || path == "/git/ref/heads/"+l.Branch || path == "/issues/"+strconv.FormatInt(l.Number, 10))
}

// ReadGitHubIssue only releases a projection after verifying the private
// repository, owner, ref and native issue in that order, on every read.
func (c Client) ReadGitHubIssue(ctx context.Context, branch string) (Connection, Page, error) {
	b, err := c.Source()
	l := c.GitHubOnly
	if err != nil || l == nil || b.Provider != "github" || c.Credentials == nil || c.Target.ResourceID == "" ||
		branch != l.Branch || !domain.SHA(l.Head) || !l.Active(c.now().Unix()) {
		return Connection{}, Page{}, Denied
	}
	c.exactRead = true
	conn, err := c.readScope(ctx, b, branch)
	if err != nil {
		return Connection{}, Page{}, err
	}
	if conn.Head != l.Head {
		return Connection{}, Page{}, domain.ErrStale
	}
	var raw githubIssue
	if err = c.call(ctx, "GET", "/issues/"+strconv.FormatInt(l.Number, 10), nil, &raw, false); err != nil {
		return Connection{}, Page{}, err
	}
	if raw.Number != l.Number || raw.ID != l.ID || raw.State != "open" && raw.State != "closed" || !l.Active(c.now().Unix()) {
		return Connection{}, Page{}, Denied
	}
	item, err := c.githubItem(ctx, raw)
	if err != nil {
		return Connection{}, Page{}, err
	}
	return conn, Page{Items: []domain.Item{item}}, nil
}
