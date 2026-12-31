package console

import (
	"encoding/json"

	"github.com/obahamondev/Minka/internal/domain"
)

const checkHeader = "X-Minka-Import-Check"

// This opt-in comparison never authorizes an admission. The existing command,
// ticket and sealed read delivery are the authority, not the caller's ticket ID.
// The same normal, actor-scoped once and importSource paths make both decisions.
type readCheck struct {
	committed string
	ticket    string
	pin       string
	marker    string
	duplicate bool
}

func (c readCheck) ref(action string) string {
	return domain.Key("reader.http.v1", c.pin, c.ticket, c.marker, action)
}

func (q *request) requirePriorImport(scope, fingerprint string) error {
	only := q.c.bindings.readerSession()
	headers := q.r.Header.Values(checkHeader)
	if only == nil || q.r.Pattern != "POST "+project+"/tracker/imports" || len(headers) != 1 ||
		len(headers[0]) != 26 || !slug.MatchString(headers[0]) || !q.c.bindings.available(sessionRef) {
		return domain.ErrDenied
	}
	var raw []byte
	actor := q.who.User.ID
	const command = `SELECT result FROM commands WHERE user_id=? AND scope=? AND fingerprint=?`
	if q.tx.QueryRow(command, actor, scope, fingerprint).Scan(&raw) != nil {
		return domain.ErrDenied
	}
	var value struct {
		Ticket   string
		Revision int64
	}
	if json.Unmarshal(raw, &value) != nil || value.Ticket != headers[0] || value.Revision != 1 {
		return domain.ErrDenied
	}
	c := &readCheck{committed: string(raw), ticket: value.Ticket, pin: only.grant.pin()}
	const sealed = `SELECT d.marker FROM issue_deliveries d JOIN tickets t
 ON t.workspace=d.workspace AND t.project=d.project AND t.id=d.ticket
 WHERE d.workspace=? AND d.project=? AND d.ticket=? AND d.revision=1 AND t.creator=?
 AND d.pin=? AND d.status='read_import'`
	if q.tx.QueryRow(sealed, q.w, q.p, c.ticket, actor, c.pin).Scan(&c.marker) != nil || !domain.Digest(c.marker) {
		return domain.ErrDenied
	}
	q.readCheck = c
	return nil
}
