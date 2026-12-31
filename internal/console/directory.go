package console

import (
	"database/sql"
	"net/url"
	"strconv"

	"github.com/obahamondev/Minka/internal/domain"
)

// The directory is an owner view of this workspace only. It deliberately
// excludes login subjects, session data and people without a membership.
type memberView struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Role     string   `json:"role"`
	Projects []string `json:"projects"`
}

func members(q *request) (any, error) {
	var version int64
	if e := q.tx.QueryRow("SELECT version FROM workspaces WHERE id=? AND owner_id=?", q.w, q.who.User.ID).Scan(&version); e != nil {
		return nil, e
	}
	params, err := url.ParseQuery(q.r.URL.RawQuery)
	if err != nil || len(params) != 0 && (len(params) != 2 || len(params["after"]) != 1 || len(params["at"]) != 1) {
		return nil, domain.ErrInvalid
	}
	after := params.Get("after")
	if len(params) != 0 && (!userName.MatchString(after) || params.Get("at") != strconv.FormatInt(version, 10)) {
		return nil, errCursor
	}
	rows, e := q.tx.Query(`WITH page AS (
 SELECT m.workspace,m.user_id,u.name,m.role FROM members m JOIN users u ON u.id=m.user_id
 WHERE m.workspace=? AND u.name>? ORDER BY u.name LIMIT 101)
 SELECT a.user_id,a.name,a.role,x.project FROM page a LEFT JOIN project_members x
 ON x.workspace=a.workspace AND x.user_id=a.user_id ORDER BY a.name,x.project`, q.w, after)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	page := []memberView{}
	out := object{"workspace": q.w, "membership_version": version}
	for rows.Next() {
		var id, name, role string
		var project sql.NullString
		if e = rows.Scan(&id, &name, &role, &project); e != nil {
			return nil, e
		}
		if len(page) == 0 || page[len(page)-1].ID != id {
			if len(page) == 100 {
				out["next_after"] = page[99].Name
				break
			}
			page = append(page, memberView{id, name, role, []string{}})
		}
		if project.Valid {
			last := &page[len(page)-1]
			last.Projects = append(last.Projects, project.String)
		}
	}
	out["members"] = page
	return out, rows.Err()
}

// A caller may go back through stable, exclusive event cursors. A new
// event above the current page never displaces an older event. Use the
// exact stream projection, so exports expose no additional fields.
func timeline(q *request) (any, error) {
	params, err := url.ParseQuery(q.r.URL.RawQuery)
	if err != nil || len(params) != 0 && (len(params) != 1 || len(params["before"]) != 1 || params.Get("before") == "") {
		return nil, domain.ErrInvalid
	}
	var high int64
	if err = q.tx.QueryRow("SELECT sequence FROM projects WHERE workspace=? AND id=?", q.w, q.p).Scan(&high); err != nil {
		return nil, err
	}
	end := high
	if v := params.Get("before"); v != "" {
		n, e := q.parseCursor(v)
		if e != nil || n < 1 || n > high {
			return nil, errCursor
		}
		end = n - 1
	}
	start := max(int64(0), end-128)
	batch, e := q.eventBatch(start)
	if e != nil {
		return nil, e
	}
	if int64(len(batch)) < end-start {
		return nil, errCursor
	}
	events := append([]Event{}, batch[:end-start]...)
	out := object{"workspace": q.w, "project": q.p, "sequence": high, "cursor": q.cursor(high), "through": q.cursor(end), "events": events}
	if start != 0 {
		out["before"] = q.cursor(start + 1)
	}
	return out, nil
}
