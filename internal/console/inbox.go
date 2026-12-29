package console

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

	"github.com/obahamondev/Minka/internal/design"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/guidance"
	"github.com/obahamondev/Minka/internal/phase"
)

type ReviewRequest struct {
	ID        string          `json:"id"`
	Ticket    string          `json:"ticket"`
	Revision  int64           `json:"revision"`
	Author    string          `json:"author"`
	Subject   string          `json:"subject"`
	Kind      string          `json:"kind"`
	Payload   json.RawMessage `json:"proposal"`
	Status    string          `json:"status"`
	Expires   int64           `json:"expires"`
	Answer    json.RawMessage `json:"answer,omitempty"`
	Responder string          `json:"responder,omitempty"`
}
type proposal struct {
	Candidate     *phase.Design     `json:"proposed_design,omitempty"`
	Package       *designRequest    `json:"package,omitempty"`
	Message       string            `json:"message"`
	Justification string            `json:"justification"`
	Impact        guidance.Proposal `json:"impact"`
	Next          *Draft            `json:"proposed_draft,omitempty"`
}

func (q *request) active(t Ticket, p Plan) error {
	latest, e := q.plan(0)
	if e != nil {
		return e
	}
	if latest.Digest != p.Digest || t.Scope.Workspace != q.w || t.Scope.Project != q.p || t.Scope.Ticket != q.t {
		return domain.ErrStale
	}
	return nil
}
func (x ReviewRequest) subject(t Ticket, p Plan) string {
	return domain.Key("inbox.v1", t.Scope, t.Digest, p.Digest, x.ID, x.Author, x.Kind, domain.Hash(x.Payload), x.Expires)
}
func (q *request) requestReview(t Ticket, p Plan, kind string, data any) (ReviewRequest, error) {
	id := rand.Text()
	if prop, ok := data.(proposal); ok && prop.Candidate != nil {
		c, e := q.candidate(t, p, prop, id)
		if e != nil {
			return ReviewRequest{}, e
		}
		prop.Package = &c.review
		data = prop
	}
	raw, e := json.Marshal(data)
	if e != nil || len(raw) > 192<<10 || domain.Sensitive(raw) {
		return ReviewRequest{}, domain.ErrDenied
	}
	x := ReviewRequest{ID: id, Ticket: q.t, Revision: t.Scope.Revision, Author: q.who.User.ID, Kind: kind, Payload: raw, Status: "pending", Expires: q.now + 900}
	x.Subject = x.subject(t, p)
	_, e = q.tx.Exec(`INSERT INTO inbox(workspace,project,ticket,revision,id,author,subject,kind,proposal,status,expires) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		q.w, q.p, q.t, x.Revision, x.ID, x.Author, x.Subject, x.Kind, raw, x.Status, x.Expires)
	if e != nil {
		return x, e
	}
	return x, q.emit(x.Revision, "review_requested", "spec", "pending", x.Subject)
}
func guide(q *request) (any, error) {
	var v struct {
		Revision  int64         `json:"revision"`
		Digest    string        `json:"revision_digest"`
		Message   string        `json:"message"`
		Reason    string        `json:"justification"`
		Restart   string        `json:"restart_node"`
		After     []string      `json:"after"`
		Candidate *phase.Design `json:"proposed_design"`
	}
	if q.decode(&v) != nil || !design.Text(v.Message, 2048) || v.Reason != "" && !design.Text(v.Reason, 2048) {
		return nil, domain.ErrInvalid
	}
	t, p, e := q.current(0)
	if e != nil {
		return nil, e
	}
	if v.Revision != t.Scope.Revision || v.Digest != t.Digest {
		return nil, domain.ErrStale
	}
	if e = q.active(t, p); e != nil {
		return nil, e
	}
	g, e := p.Config.graph(q.c.graph)
	if e != nil {
		return nil, e
	}
	req := guidance.Request{Message: v.Message, Justification: v.Reason, RestartNode: v.Restart, Before: t.Draft.Criteria, After: v.After}
	impact, e := guidance.Plan(t.Scope, req, g)
	if e != nil {
		return nil, e
	}
	if v.Candidate != nil && impact.Kind != guidance.Change {
		return nil, domain.ErrInvalid
	}
	if impact.Kind == guidance.Clarification {
		return object{"impact": impact, "current_criteria": t.Draft.Criteria, "continued": false}, nil
	}
	if t.Creator != q.who.User.ID {
		return nil, domain.ErrDenied
	}
	data := proposal{Message: v.Message, Justification: v.Reason, Impact: impact}
	if impact.Kind == guidance.Change && p.Config.Tracker != "local" {
		return nil, domain.ErrWait
	}
	if impact.Kind == guidance.Change {
		next := t.Draft
		if v.After != nil && !slices.Equal(v.After, t.Draft.Criteria) {
			next.Criteria = v.After
		} else {
			next.Context += "\n" + v.Message
		}
		if !next.valid() {
			return nil, domain.ErrInvalid
		}
		data.Next = &next
		prior, e := q.priorDesign(t)
		if e != nil {
			return nil, e
		}
		if prior != "" {
			if impact.RestartNode != "triage" && impact.RestartNode != "intake" && impact.RestartNode != "spec" {
				req.RestartNode = "spec"
				data.Impact, e = guidance.Plan(t.Scope, req, g)
				if e != nil {
					return nil, e
				}
			}
			if v.Candidate == nil {
				return object{"next": "provide_design", "before": prior, "impact": data.Impact, "proposed_draft": next, "continued": false}, nil
			}
			data.Candidate = v.Candidate
		} else if v.Candidate != nil {
			return nil, domain.ErrStale
		}
	}
	reqID, e := q.requestReview(t, p, impact.Kind, data)
	return object{"request": reqID, "continued": false}, e
}

const inboxFields = `id,ticket,revision,author,subject,kind,proposal,status,expires,answer,COALESCE(responder,'')`

func readRequest(r interface{ Scan(...any) error }) (ReviewRequest, error) {
	var x ReviewRequest
	var raw, answer []byte
	e := r.Scan(&x.ID, &x.Ticket, &x.Revision, &x.Author, &x.Subject, &x.Kind, &raw, &x.Status, &x.Expires, &answer, &x.Responder)
	x.Payload = raw
	x.Answer = answer
	return x, e
}
func inbox(q *request) (any, error) {
	rows, e := q.tx.Query("SELECT "+inboxFields+` FROM inbox WHERE workspace=? AND project=? ORDER BY CASE WHEN status='pending' AND expires>? THEN 0 ELSE 1 END,rowid DESC LIMIT 100`, q.w, q.p, q.now)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []ReviewRequest{}
	for rows.Next() {
		x, e := readRequest(rows)
		if e != nil {
			return nil, e
		}
		if x.Status == "pending" && x.Expires <= q.now {
			x.Status = "expired"
		}
		out = append(out, x)
	}
	return object{"requests": out}, rows.Err()
}
func decide(q *request) (any, error) {
	var v struct {
		Revision int64  `json:"revision"`
		Subject  string `json:"subject"`
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
		Answer   string `json:"answer"`
		Manifest string `json:"manifest_digest,omitempty"`
	}
	if q.decode(&v) != nil || !domain.Digest(v.Subject) || !design.Text(v.Reason, 1024) || !slices.Contains([]string{"approve", "reject", "answer"}, v.Decision) {
		return nil, domain.ErrInvalid
	}
	x, e := readRequest(q.tx.QueryRow("SELECT "+inboxFields+" FROM inbox WHERE workspace=? AND project=? AND id=?", q.w, q.p, q.r.PathValue("id")))
	if e != nil {
		return nil, e
	}
	q.t = x.Ticket
	t, p, e := q.current(0)
	if e != nil {
		return nil, e
	}
	if e = q.active(t, p); e != nil {
		return nil, e
	}
	if x.Status != "pending" || x.Subject != v.Subject || x.Expires <= q.now || t.Scope.Revision != v.Revision || x.Revision != v.Revision || x.Subject != x.subject(t, p) {
		return nil, domain.ErrStale
	}
	if v.Manifest != "" && (v.Decision != "approve" || x.Kind != guidance.Change && x.Kind != "design") {
		return nil, domain.ErrInvalid
	}
	if x.Kind == guidance.NeedsInput {
		var ask proposal
		if x.Author != q.who.User.ID || v.Decision != "answer" || domain.Strict(x.Payload, &ask) != nil || len(ask.Impact.Questions) != 1 {
			return nil, domain.ErrDenied
		}
		question := ask.Impact.Questions[0]
		if !design.Text(v.Answer, 1024) || !question.AllowText && !slices.Contains(question.Options, v.Answer) {
			return nil, domain.ErrInvalid
		}
	} else if ranks[q.role] < ranks["admin"] || q.who.User.ID == x.Author || v.Decision == "answer" || v.Answer != "" {
		return nil, domain.ErrDenied
	}
	next := object{"id": x.ID, "subject": x.Subject, "ticket": x.Ticket, "revision": x.Revision, "execution_authorized": false}
	state := map[string]string{"approve": "approved", "reject": "rejected", "answer": "answered"}[v.Decision]
	next["status"] = state
	raw, _ := json.Marshal(v)
	if _, e = q.tx.Exec("UPDATE inbox SET status=?,answer=?,responder=? WHERE workspace=? AND project=? AND id=?", state, raw, q.who.User.ID, q.w, q.p, x.ID); e != nil {
		return nil, e
	}
	if e = q.emit(x.Revision, "review_decided", "spec", state, x.Subject); e != nil {
		return nil, e
	}
	switch x.Kind {
	case guidance.NeedsInput:
		next["next"] = "review_answer"
	case "design":
		if state == "approved" {
			var mid string
			e = q.tx.QueryRow("SELECT digest FROM designs WHERE workspace=? AND project=? AND ticket=? AND revision=?", q.w, q.p, q.t, x.Revision).Scan(&mid)
			if e != nil {
				return nil, e
			}
			man, b, e := q.loadDesign(t, p, mid)
			if e != nil {
				return nil, e
			}
			g, e := p.Config.graph(q.c.graph)
			if e != nil {
				return nil, e
			}
			if _, e = phase.VerifyReview(b, p.policy(q.p, g), t.scope(p)); e != nil {
				return nil, e
			}
			var item designRequest
			if domain.Strict(x.Payload, &item) != nil || item.Digest != mid || item.Subject != man.Subject() || v.Manifest != "" && v.Manifest != mid {
				return nil, domain.ErrStale
			}
			next["review_digest"] = mid
		}
	case guidance.Change:
		if state == "approved" {
			var prop proposal
			if domain.Strict(x.Payload, &prop) != nil || prop.Next == nil || !prop.Impact.RequiresApproval || prop.Impact.Scope != t.Scope || prop.Impact.WorkflowDigest != p.Workflow || x.Author != t.Creator {
				return nil, domain.ErrCorrupt
			}
			prior, e := q.priorDesign(t)
			if e != nil {
				return nil, e
			}
			var staged candidate
			if prior != "" {
				if prop.Package == nil || prop.Package.Diff == nil || prop.Package.Diff.Before != prior || v.Manifest != prop.Package.Digest {
					return nil, domain.ErrStale
				}
				staged, e = q.checkedCandidate(x, t, p, prop)
				if e != nil {
					return nil, e
				}
			} else if prop.Candidate != nil || prop.Package != nil || v.Manifest != "" {
				return nil, domain.ErrStale
			}
			var rev int64
			e = q.tx.QueryRow("UPDATE tickets SET revision=revision+1 WHERE workspace=? AND project=? AND id=? AND revision=? RETURNING revision", q.w, q.p, q.t, x.Revision).Scan(&rev)
			if errors.Is(e, sql.ErrNoRows) {
				return nil, domain.ErrStale
			}
			if e != nil {
				return nil, e
			}
			if _, e = q.tx.Exec("UPDATE inbox SET status='superseded' WHERE workspace=? AND project=? AND ticket=? AND revision=? AND status='pending'", q.w, q.p, q.t, x.Revision); e != nil {
				return nil, e
			}
			if e = q.addRevision(p, rev, *prop.Next, x.Subject); e != nil {
				return nil, e
			}
			if prior != "" {
				if e = q.approvedDesign(staged, x, p); e != nil {
					return nil, e
				}
				next["review"] = q.reviewLinks(rev, v.Manifest)
			}
			next["revision"] = rev
			next["affected"] = prop.Impact.Affected
		}
	default:
		return nil, domain.ErrDenied
	}
	return next, nil
}

// A later role grant must not revive an old request to change the project.
// Keep the immutable proposal and its last status available for audit.
func (q *request) expireRequests(uid string) error {
	rows, e := q.tx.Query(`UPDATE inbox SET status='superseded' WHERE workspace=? AND author=? AND status='pending'
 AND NOT EXISTS (SELECT 1 FROM members m LEFT JOIN project_members x
 ON x.workspace=m.workspace AND x.project=inbox.project AND x.user_id=m.user_id
 WHERE m.workspace=inbox.workspace AND m.user_id=inbox.author AND (m.role IN ('owner','admin') OR x.role='editor'))
 RETURNING project,ticket,revision,subject`, q.w, uid)
	if e != nil {
		return e
	}
	type removed struct {
		project, ticket, subject string
		rev                      int64
	}
	var affected []removed
	for rows.Next() {
		var r removed
		if e = rows.Scan(&r.project, &r.ticket, &r.rev, &r.subject); e != nil {
			rows.Close()
			return e
		}
		affected = append(affected, r)
	}
	if e = rows.Err(); e != nil {
		rows.Close()
		return e
	}
	if e = rows.Close(); e != nil {
		return e
	}
	for _, r := range affected {
		event := *q
		event.p, event.t = r.project, r.ticket
		if e = event.emit(r.rev, "review_superseded", "spec", "author_revoked", r.subject); e != nil {
			return e
		}
	}
	return nil
}
