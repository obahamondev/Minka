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
	Tracker           *trackerImpact    `json:"tracker_change,omitempty"`
	Stage             *stageImpact      `json:"transition,omitempty"`
	RequestedNode     string            `json:"requested_node,omitempty"`
	RequestedCriteria []string          `json:"requested_criteria,omitempty"`
	PreviewDigest     string            `json:"preview_digest,omitempty"`
	Accepted          bool              `json:"accepted,omitempty"`
	Context           *reviewContext    `json:"review_context,omitempty"`
	Candidate         *phase.Design     `json:"proposed_design,omitempty"`
	Package           *designRequest    `json:"package,omitempty"`
	Message           string            `json:"message"`
	Justification     string            `json:"justification"`
	Impact            guidance.Proposal `json:"impact"`
	Next              *Draft            `json:"proposed_draft,omitempty"`
}

func (q *request) active(t Ticket, p Plan) error {
	if q.t == portableTicket || t.Scope.Ticket == portableTicket {
		return domain.ErrDenied
	}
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
func guide(q *request) (any, error) { return processGuidance(q, false) }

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

type reviewDecision struct {
	Revision int64  `json:"revision"`
	Subject  string `json:"subject"`
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
	Answer   string `json:"answer"`
	Manifest string `json:"manifest_digest,omitempty"`
}

func decisionState(action string) string {
	switch action {
	case "approve":
		return "approved"
	case "reject":
		return "rejected"
	case "answer":
		return "answered"
	default:
		return ""
	}
}

func responseDraft(t Ticket, x ReviewRequest, ask proposal, v reviewDecision) object {
	// Preserve the original intent and criteria. The creator may edit
	// this draft and must explicitly preview any resulting change.
	follow := object{"revision": x.Revision, "revision_digest": t.Digest, "message": ask.Message}
	if ask.RequestedCriteria != nil {
		follow["after"] = ask.RequestedCriteria
	}
	if ask.RequestedNode != "" {
		follow["restart_node"] = ask.RequestedNode
	}
	if ask.Impact.Questions[0].ID == "justification" {
		follow["justification"] = v.Answer
	} else if ask.Justification != "" {
		follow["justification"] = ask.Justification
	}
	return follow
}

func decide(q *request) (any, error) {
	var v reviewDecision
	if q.decode(&v) != nil || !domain.Digest(v.Subject) || !design.Text(v.Reason, 1024) || decisionState(v.Decision) == "" {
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
	// The reviewer and the request author are independent principals.
	// Reauthorize both at decision time, including project-specific grants.
	var authorRole string
	if x.Author != t.Creator {
		return nil, domain.ErrDenied
	}
	e = q.tx.QueryRow("SELECT COALESCE("+projectRole+",'')"+projectJoins+"WHERE p.workspace=? AND p.id=? AND m.user_id=?", q.w, q.p, x.Author).Scan(&authorRole)
	if errors.Is(e, sql.ErrNoRows) || e == nil && ranks[authorRole] < ranks["editor"] {
		return nil, domain.ErrStale
	}
	if e != nil {
		return nil, e
	}
	if v.Manifest != "" && (v.Decision != "approve" || x.Kind != guidance.Change && x.Kind != "design") {
		return nil, domain.ErrInvalid
	}
	var ask proposal
	if x.Kind == guidance.NeedsInput {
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
	state := decisionState(v.Decision)
	next["status"] = state
	raw, _ := json.Marshal(v)
	var applied string
	e = q.tx.QueryRow(`UPDATE inbox SET status=?,answer=?,responder=? WHERE workspace=? AND project=? AND ticket=? AND revision=? AND id=?
       AND status='pending' AND subject=? AND expires>? RETURNING subject`, state, raw, q.who.User.ID, q.w, q.p, q.t, x.Revision, x.ID, x.Subject, q.now).Scan(&applied)
	if errors.Is(e, sql.ErrNoRows) {
		return nil, domain.ErrStale
	}
	if e != nil {
		return nil, e
	}
	if e = q.emit(x.Revision, "review_decided", "spec", state, x.Subject); e != nil {
		return nil, e
	}
	switch x.Kind {
	case guidance.NeedsInput:
		next["next"] = "review_answer"
		next["revision_digest"] = t.Digest
		next["answer_digest"] = domain.Key("console.input.v1", x.Subject, raw)
		next["continued"] = false
		next["draft_guidance"] = responseDraft(t, x, ask, v)
	case "design":
		if state == "approved" {
			if blocked, err := q.needsSourceReview(t, p); err != nil {
				return nil, err
			} else if blocked {
				return nil, domain.ErrWait
			}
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
				// Diff values are typed at render time. JSON decoding would turn
				// them into maps and change their canonical field order.
				prop.Package = &staged.review
			} else if prop.Candidate != nil || prop.Package != nil || v.Manifest != "" {
				return nil, domain.ErrStale
			}
			if e = q.verifyChange(t, p, prop); e != nil {
				return nil, e
			}
			var rev int64
			e = q.tx.QueryRow("UPDATE tickets SET revision=revision+1 WHERE workspace=? AND project=? AND id=? AND revision=? RETURNING revision", q.w, q.p, q.t, x.Revision).Scan(&rev)
			if errors.Is(e, sql.ErrNoRows) {
				return nil, domain.ErrStale
			}
			if e != nil {
				return nil, e
			}
			rows, e := q.tx.Query(`UPDATE inbox SET status='superseded' WHERE workspace=? AND project=? AND ticket=? AND revision=? AND status='pending'
                    RETURNING project,ticket,revision,subject`, q.w, q.p, q.t, x.Revision)
			if e != nil {
				return nil, e
			}
			if e = q.reportSuperseded(rows, "revision_advanced"); e != nil {
				return nil, e
			}
			if e = q.applyChange(t, p, rev, prop, x.Subject); e != nil {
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
	return q.reportSuperseded(rows, "author_revoked")
}

func (q *request) reportSuperseded(rows *sql.Rows, reason string) error {
	type removed struct {
		project, ticket, subject string
		rev                      int64
	}
	var affected []removed
	for rows.Next() {
		var r removed
		if e := rows.Scan(&r.project, &r.ticket, &r.rev, &r.subject); e != nil {
			rows.Close()
			return e
		}
		affected = append(affected, r)
	}
	if e := rows.Err(); e != nil {
		rows.Close()
		return e
	}
	if e := rows.Close(); e != nil {
		return e
	}
	for _, r := range affected {
		event := *q
		event.p, event.t = r.project, r.ticket
		if e := event.emit(r.rev, "review_superseded", "spec", reason, r.subject); e != nil {
			return e
		}
	}
	return nil
}
