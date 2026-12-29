package console

import (
	"database/sql"
	"net/url"
	"slices"
	"strconv"

	"github.com/obahamondev/Minka/internal/design"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/guidance"
)

// This is an allowlisted projection of a project event. Never send a
// proposal blob, arbitrary event payload, prompt, tool argument or login ID.
type threadEntry struct {
	Draft    object   `json:"draft_guidance,omitempty"`
	Seq      int64    `json:"sequence"`
	Time     int64    `json:"occurred"`
	Action   string   `json:"action"`
	Phase    string   `json:"phase"`
	State    string   `json:"state"`
	Subject  string   `json:"subject"`
	Source   string   `json:"source"`
	Yours    bool     `json:"yours,omitempty"`
	Review   string   `json:"review_id,omitempty"`
	Kind     string   `json:"kind,omitempty"`
	Message  string   `json:"message,omitempty"`
	Reason   string   `json:"reason,omitempty"`
	Question string   `json:"question,omitempty"`
	Options  []string `json:"options,omitempty"`
	actor    string
}

func (ev *threadEntry) projectReview(t Ticket, p Plan, x ReviewRequest, viewer string) error {
	if x.Subject != ev.Subject || x.Subject != x.subject(t, p) || x.Ticket != t.Scope.Ticket || x.Revision != t.Scope.Revision || x.Author != t.Creator {
		return domain.ErrCorrupt
	}
	ev.Review, ev.Kind = x.ID, x.Kind
	switch ev.Action {
	case "review_requested":
		if ev.actor != x.Author || ev.State != "pending" {
			return domain.ErrCorrupt
		}
		ev.Source = "creator"
		if x.Kind == "design" {
			break
		}
		var prop proposal
		if (x.Kind != guidance.Change && x.Kind != guidance.NeedsInput) || domain.Strict(x.Payload, &prop) != nil || prop.Impact.Scope != t.Scope ||
			prop.Impact.Kind != x.Kind || !design.Text(prop.Message, 2048) || (prop.Justification != "" && !design.Text(prop.Justification, 2048)) {
			return domain.ErrCorrupt
		}
		ev.Message, ev.Reason = prop.Message, prop.Justification
		if x.Kind == guidance.NeedsInput {
			if len(prop.Impact.Questions) != 1 {
				return domain.ErrCorrupt
			}
			question := prop.Impact.Questions[0]
			if !design.Text(question.Prompt, 1024) || len(question.Options) > 16 {
				return domain.ErrCorrupt
			}
			for _, option := range question.Options {
				if !design.Text(option, 512) {
					return domain.ErrCorrupt
				}
			}
			ev.Question, ev.Options = question.Prompt, question.Options
		}
	case "review_decided":
		var v reviewDecision
		if x.Responder == "" || x.Responder != ev.actor || x.Status != ev.State || domain.Strict(x.Answer, &v) != nil || v.Subject != ev.Subject || v.Revision != x.Revision ||
			!design.Text(v.Reason, 1024) || decisionState(v.Decision) != ev.State {
			return domain.ErrCorrupt
		}
		ev.Reason = v.Reason
		if v.Decision == "answer" {
			if x.Kind != guidance.NeedsInput || x.Responder != x.Author || !design.Text(v.Answer, 1024) {
				return domain.ErrCorrupt
			}
			ev.Source, ev.Message = "creator", v.Answer
			if viewer == x.Author {
				var ask proposal
				if domain.Strict(x.Payload, &ask) != nil || ask.Impact.Scope != t.Scope || ask.Impact.Kind != guidance.NeedsInput || len(ask.Impact.Questions) != 1 || !design.Text(ask.Message, 2048) {
					return domain.ErrCorrupt
				}
				ev.Draft = responseDraft(t, x, ask, v)
			}
		} else {
			if x.Responder == x.Author || v.Answer != "" || x.Kind == guidance.NeedsInput {
				return domain.ErrCorrupt
			}
			ev.Source = "reviewer"
		}
	default:
		return domain.ErrCorrupt
	}
	ev.Yours = ev.actor == viewer
	return nil
}

// The sequence is shared with the snapshot and SSE stream. Read older
// pages only under the same project cursor and ticket revision. The next
// cursor is an event sequence local to this exact ticket and revision.
func thread(q *request) (any, error) {
	params, e := url.ParseQuery(q.r.URL.RawQuery)
	if e != nil || len(params["at"]) != 1 || len(params["revision"]) != 1 || len(params["before"]) > 1 {
		return nil, domain.ErrInvalid
	}
	for key := range params {
		if key != "revision" && key != "before" && key != "at" {
			return nil, domain.ErrInvalid
		}
	}
	rev, e := revisionParam(q.r)
	if e != nil || rev == 0 {
		return nil, domain.ErrInvalid
	}
	t, p, e := q.current(rev)
	if e != nil {
		return nil, e
	}
	var seq int64
	var resumable bool
	if e = q.tx.QueryRow("SELECT p.sequence,t.revision=? AND p.version=? FROM projects p JOIN tickets t ON t.workspace=p.workspace AND t.project=p.id WHERE p.workspace=? AND p.id=? AND t.id=?", rev, p.Version, q.w, q.p, q.t).Scan(&seq, &resumable); e != nil {
		return nil, e
	}
	if params.Get("at") != q.cursor(seq) {
		return nil, errCursor
	}
	last := seq
	if params.Has("before") {
		before, err := strconv.ParseInt(params.Get("before"), 10, 64)
		if err != nil || before <= 0 || before > seq {
			return nil, errCursor
		}
		var found bool
		if e = q.tx.QueryRow("SELECT EXISTS(SELECT 1 FROM events WHERE workspace=? AND project=? AND ticket=? AND revision=? AND sequence=?)", q.w, q.p, q.t, rev, before).Scan(&found); e != nil {
			return nil, e
		}
		if !found {
			return nil, errCursor
		}
		last = before - 1
	}
	rows, e := q.tx.Query(`SELECT sequence,occurred,kind,phase,state,subject,actor FROM events
 WHERE workspace=? AND project=? AND ticket=? AND revision=? AND sequence<=? ORDER BY sequence DESC LIMIT 33`, q.w, q.p, q.t, rev, last)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	entries := make([]threadEntry, 0, 32)
	var before int64
	for rows.Next() {
		if len(entries) == 32 {
			before = entries[len(entries)-1].Seq
			break
		}
		v := threadEntry{Source: "control_event"}
		if e = rows.Scan(&v.Seq, &v.Time, &v.Action, &v.Phase, &v.State, &v.Subject, &v.actor); e != nil {
			return nil, e
		}
		if !domain.Digest(v.Subject) || !domain.ID(v.Phase) || !domain.ID(v.Action) || !domain.ID(v.State) || v.Seq <= 0 || v.Time < 1 {
			return nil, domain.ErrCorrupt
		}
		if q.t == portableTicket {
			v.Source = "operator_observation"
		}
		entries = append(entries, v)
	}
	if e = rows.Close(); e != nil {
		return nil, e
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	slices.Reverse(entries)
	for i := range entries {
		v := &entries[i]
		if v.Action != "review_requested" && v.Action != "review_decided" {
			continue
		}
		x, err := readRequest(q.tx.QueryRow("SELECT "+inboxFields+" FROM inbox WHERE workspace=? AND project=? AND ticket=? AND revision=? AND subject=?", q.w, q.p, q.t, rev, v.Subject))
		if err == sql.ErrNoRows {
			return nil, domain.ErrCorrupt
		}
		if err != nil {
			return nil, err
		}
		if e = v.projectReview(t, p, x, q.who.User.ID); e != nil {
			return nil, e
		}
		if !resumable || ranks[q.role] < ranks["editor"] || q.t == portableTicket {
			v.Draft = nil
		}
	}
	return object{"scope": t.Scope, "revision_digest": t.Digest, "policy_digest": p.Digest, "through": q.cursor(seq), "before": before, "entries": entries, "execution_authorized": false}, nil
}
