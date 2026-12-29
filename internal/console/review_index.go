package console

import (
	"net/url"
	"strconv"

	"github.com/obahamondev/Minka/internal/domain"
)

const reviewPageSize = 25

// Metadata pages contain no proposals, answers, design documents or free
// text. A project cursor detects mutations. The first deadline detects
// changes in ordering caused by time alone, without a new ledger event.
func (q *request) reviewCursor(page bool) (url.Values, error) {
	params, e := url.ParseQuery(q.r.URL.RawQuery)
	if e != nil || len(params["at"]) != 1 {
		return nil, domain.ErrInvalid
	}
	for k, v := range params {
		if len(v) != 1 || k != "at" && (!page || k != "offset" && k != "pin") {
			return nil, domain.ErrInvalid
		}
	}
	var seq int64
	if e = q.tx.QueryRow("SELECT sequence FROM projects WHERE workspace=? AND id=?", q.w, q.p).Scan(&seq); e != nil {
		return nil, e
	}
	if params.Get("at") != q.cursor(seq) {
		return nil, errCursor
	}
	return params, nil
}

type reviewIndexItem struct {
	ID       string `json:"id"`
	Ticket   string `json:"ticket"`
	Revision int64  `json:"revision"`
	Author   string `json:"author"`
	Subject  string `json:"subject"`
	Kind     string `json:"kind"`
	Status   string `json:"status"`
	Expires  int64  `json:"expires"`
	Risk     bool   `json:"recorded_risk"`
}

func reviewIndex(q *request) (any, error) {
	params, e := q.reviewCursor(true)
	if e != nil {
		return nil, e
	}
	var total, pending, deadline int64
	if e = q.tx.QueryRow(`SELECT COUNT(*),COUNT(CASE WHEN status='pending' AND expires>? THEN 1 END),
   COALESCE(MIN(CASE WHEN status='pending' AND expires>? THEN expires END),0)
   FROM inbox WHERE workspace=? AND project=?`, q.now, q.now, q.w, q.p).Scan(&total, &pending, &deadline); e != nil {
		return nil, e
	}
	at := params.Get("at")
	pin := domain.Key("console.inbox.index.v1", q.who.User.ID, q.role, at, total, pending, deadline)
	var offset int64
	if params.Has("offset") || params.Has("pin") {
		raw := params.Get("offset")
		offset, e = strconv.ParseInt(raw, 10, 64)
		if e != nil || strconv.FormatInt(offset, 10) != raw || offset < 0 || offset%reviewPageSize != 0 || !domain.Digest(params.Get("pin")) {
			return nil, domain.ErrInvalid
		}
		if params.Get("pin") != pin || offset >= total {
			return nil, errCursor
		}
	}
	// "recorded_risk" means an explicit, nonempty list of risks in the
	// structured proposal. It is not a severity estimate or a model judgment.
	rows, e := q.tx.Query(`WITH scoped AS (
 SELECT rowid AS ord,id,ticket,revision,author,subject,kind,status,expires,
   status='pending' AND expires>? AS active,
   COALESCE(json_array_length(CAST(proposal AS TEXT),'$.impact.risks'),0)>0 AS risk
 FROM inbox WHERE workspace=? AND project=?)
 SELECT id,ticket,revision,author,subject,kind,status,expires,risk FROM scoped
 ORDER BY active DESC,CASE WHEN active THEN risk END DESC,
 CASE WHEN active THEN expires END ASC,ord DESC LIMIT ? OFFSET ?`, q.now, q.w, q.p, reviewPageSize, offset)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	cards := []reviewIndexItem{}
	for rows.Next() {
		var x reviewIndexItem
		if e = rows.Scan(&x.ID, &x.Ticket, &x.Revision, &x.Author, &x.Subject, &x.Kind, &x.Status, &x.Expires, &x.Risk); e != nil {
			return nil, e
		}
		if x.Status == "pending" && x.Expires <= q.now {
			x.Status = "expired"
		}
		cards = append(cards, x)
	}
	return object{"requests": cards, "cursor": at, "pin": pin, "offset": offset, "limit": reviewPageSize, "total": total, "pending": pending, "next_expiry": deadline, "as_of": q.now}, rows.Err()
}

// Resolve one immutable subject through its authorized ticket, including
// items outside the latest 100 requests for a revision. Recompute advice
// from the same policy, grant and budget rules as the governance inspector.
func reviewDetail(q *request) (any, error) {
	if _, e := q.reviewCursor(false); e != nil {
		return nil, e
	}
	id := q.r.PathValue("id")
	if len(id) != 26 || !slug.MatchString(id) {
		return nil, domain.ErrInvalid
	}
	x, e := readRequest(q.tx.QueryRow("SELECT "+inboxFields+" FROM inbox WHERE workspace=? AND project=? AND id=?", q.w, q.p, id))
	if e != nil {
		return nil, e
	}
	q.t = x.Ticket
	t, p, e := q.current(x.Revision)
	if e != nil {
		return nil, e
	}
	active, e := q.reviewCurrent(t, p)
	if e != nil {
		return nil, e
	}
	var budget reviewBudget
	if active && x.Status == "pending" && x.Expires > q.now {
		state, e := q.reviewContext(t, p, nil)
		if e != nil {
			return nil, e
		}
		budget = state.Budget
	}
	return q.projectReview(t, p, x, active && !observedTicket(q.t), budget)
}
