package console

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/telemetry"
	"github.com/obahamondev/Minka/internal/tracker"
)

// These are historical, local observations, never an entitlement or a
// certification that a provider credential was revoked. In particular,
// 401, 403 and loss of repository visibility may all cause check_access.
type ReaderChecks struct {
	Probe      bool `json:"pinned_probe_before_import"`
	Replay     bool `json:"same_key_same_ticket_http_200"`
	Conflict   bool `json:"other_key_rejected_http_409"`
	LaterRead  bool `json:"same_issue_read_after_import"`
	LostAccess bool `json:"sync_access_unavailable_after_read"`
}

func (q *request) singleReaderTicket(dir string) (string, error) {
	b, err := OpenTrackerBindings(dir)
	if err != nil || b == nil || len(b.grants) != 1 {
		return "", errAccessScope
	}
	marker := filepath.Join(b.path, "reader.used")
	st, err := os.Lstat(marker)
	if err != nil || st.Size() != 0 || !private(marker, false) || st.Mode() != 0600 {
		return "", errAccessScope
	}
	var g trackerGrant
	for _, v := range b.grants {
		g = v
	}
	if g.Actor != q.who.User.ID || g.Workspace != q.w || g.Project != q.p ||
		g.Issue == nil || g.Issue.Until-g.Issue.Issued > 1800 || g.Read != sessionRef || g.ShowTitles {
		return "", errAccessScope
	}
	var id string
	const query = `SELECT min(ticket) FROM issue_deliveries WHERE workspace=? AND project=? AND revision=1
     AND pin=? AND status='read_import' HAVING count(*)=1`
	if q.tx.QueryRow(query, q.w, q.p, g.pin()).Scan(&id) != nil || len(id) != 26 || !slug.MatchString(id) {
		return "", errAccessScope
	}
	return id, nil
}

func (q *request) readerChecks(p Plan, g trackerGrant, marker, native string, seq, since int64, w *telemetry.Window) (*ReaderChecks, error) {
	// A failed last sync erases the current receipt. Verify the old probe
	// and the last successful single-issue sync by recomputing their exact
	// event identities, including the original poll and independent HTTP trace.
	c := readCheck{ticket: q.t, pin: g.pin(), marker: marker}
	out := &ReaderChecks{Replay: w.TrackerResult(c.ref("replay"), 200), Conflict: w.TrackerResult(c.ref("duplicate"), 409)}
	poll, err := q.poll(p, g)
	if err != nil {
		return nil, err
	}
	if poll.probe == "" {
		return out, nil
	}
	event := func(kind, state, subject string) int64 {
		var at, n int64
		const query = `SELECT sequence,occurred FROM events WHERE workspace=? AND project=?
         AND actor=? AND kind=? AND state=? AND subject=? AND occurred BETWEEN ? AND ?`
		if q.tx.QueryRow(query, q.w, q.p, g.Actor, kind, state, subject, since, q.now).Scan(&n, &at) != nil ||
			!g.active(at) || !w.TrackerResult(q.trackerAnchor(kind, subject, at), 200) {
			return 0
		}
		return n
	}
	raw, err := json.Marshal(tracker.Connection{Provider: "github", Scope: g.Scope, Resource: g.Resource,
		Head: g.Base, Branch: g.Branch, Capabilities: []string{"metadata", "issues", "contents"}})
	if err != nil {
		return nil, err
	}
	verified := event("tracker_checked", "verified", domain.Key(p.Digest, g.pin(), poll.probe, "verified", raw))
	out.Probe = verified > 0 && verified < seq
	var item trackerSummary
	if err = q.tx.QueryRow("SELECT summary FROM tracker_items"+pollScope+" AND native=?", q.w, q.p, p.Version, g.Actor, g.pin(), native).Scan(&raw); err != nil || domain.Strict(raw, &item) != nil || !item.valid(g) || item.Ticket != q.t || item.ID != native {
		return nil, errAccessScope
	}
	syncEvent := func(attempt, state string) int64 {
		return event("tracker_sync", state, domain.Key(g.pin(), poll.probe, attempt, state))
	}
	reread := syncEvent(item.Seen, "synced")
	out.LaterRead = out.Probe && reread > seq
	out.LostAccess = out.LaterRead && poll.status == "check_access" && syncEvent(poll.attempt, poll.status) > reread
	return out, nil
}
