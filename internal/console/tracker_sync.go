package console

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"strconv"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/tracker"
)

const pollScope = " WHERE workspace=? AND project=? AND version=? AND actor=? AND pin=?"

type pollState struct {
	attempt, status, cursor, probe string
	until, updated                 int64
}

func (q *request) poll(p Plan, g trackerGrant) (pollState, error) {
	var s pollState
	e := q.tx.QueryRow("SELECT attempt,status,cursor,until_time,updated,probe FROM tracker_polls"+pollScope,
		q.w, q.p, p.Version, g.Actor, g.pin()).Scan(&s.attempt, &s.status, &s.cursor, &s.until, &s.updated, &s.probe)
	if errors.Is(e, sql.ErrNoRows) {
		s.status = "idle"
		e = nil
	}
	return s, e
}

func (q *request) readGrant(p Plan, probeID string) (trackerGrant, tracker.Connection, error) {
	g, ok := q.grantFor(p)
	if !ok {
		return trackerGrant{}, tracker.Connection{}, domain.ErrWait
	}
	link, e := q.connection(p)
	if e != nil {
		return g, tracker.Connection{}, e
	}
	if link.Status == "rate_limited" {
		return g, tracker.Connection{}, errLimit
	}
	if link.Receipt == nil {
		return g, tracker.Connection{}, domain.ErrWait
	}
	if link.Probe != probeID {
		return g, tracker.Connection{}, domain.ErrStale
	}
	return g, *link.Receipt, nil
}

// One explicit command acquires a short lease on a single provider page.
// The command, its idempotency key and the lease commit before any network I/O.
func startTrackerSync(q *request) (any, error) {
	var input struct {
		Version int64  `json:"expected_version"`
		Probe   string `json:"probe_id"`
		Read    bool   `json:"confirm_read"`
	}
	if q.decode(&input) != nil || input.Version <= 0 || !slug.MatchString(input.Probe) {
		return nil, domain.ErrInvalid
	}
	if !input.Read {
		return nil, domain.ErrDenied
	}
	p, e := q.plan(0)
	if e != nil {
		return nil, e
	}
	if p.Version != input.Version {
		return nil, domain.ErrStale
	}
	g, pin, e := q.readGrant(p, input.Probe)
	if e != nil {
		return nil, e
	}
	s, e := q.poll(p, g)
	if e != nil {
		return nil, e
	}
	if s.until > q.now {
		if s.status == "rate_limited" {
			return nil, errLimit
		}
		return nil, domain.ErrConflict
	}
	if !q.c.allow("tracker-sync:"+g.Actor, 12) {
		return nil, errLimit
	}
	id := rand.Text()
	_, e = q.tx.Exec(`INSERT INTO tracker_polls VALUES(?,?,?,?,?,?,?,'syncing','',?,?)
 ON CONFLICT(workspace,project,version,actor,pin) DO UPDATE SET probe=excluded.probe,attempt=excluded.attempt,
 status='syncing',until_time=excluded.until_time,updated=excluded.updated`, q.w, q.p, p.Version, g.Actor, g.pin(), input.Probe, id, g.expires(q.now+30), q.now)
	if e != nil {
		return nil, e
	}
	q.after = func(ctx context.Context) error {
		bounded, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		var page tracker.Page
		client, closeKeys, err := q.trackerClient(bounded, p, g, false, func() error {
			if _, _, err := q.readGrant(p, input.Probe); err != nil {
				return err
			}
			current, err := q.poll(p, g)
			if err != nil {
				return err
			}
			if current.status != "syncing" || current.attempt != id || current.probe != input.Probe || current.until <= q.now {
				return domain.ErrStale
			}
			return nil
		})
		if err == nil {
			defer closeKeys()
			var fresh tracker.Connection
			if g.Issue != nil {
				fresh, page, err = client.ReadGitHubIssue(bounded, p.Config.Branch)
			} else {
				fresh, err = client.Probe(bounded, p.Config.Branch)
			}
			if err == nil && (!verified(p, g, fresh) || domain.Key(fresh) != domain.Key(pin)) {
				err = domain.ErrStale
			}
			if err == nil && g.Issue == nil {
				page, err = client.Discover(bounded, s.cursor)
			}
		}
		save := func(failure error) error {
			return q.scoped(ctx, p, g, func() error {
				if _, _, e := q.readGrant(p, input.Probe); e != nil {
					return e
				}
				state, until := providerStatus(failure, q.now)
				cursor := s.cursor
				if failure == nil {
					if e := q.ingestPage(p, g, page, id); e != nil {
						return e
					}
					state, cursor = "synced", page.Next
				} else if state == "check_access" || state == "scope_changed" || state == "rate_limited" {
					if _, e := q.tx.Exec("UPDATE connections SET status=?,receipt=NULL,updated=?,expires=?"+pollScope+" AND probe=?",
						state, q.now, g.expires(until), q.w, q.p, p.Version, g.Actor, g.pin(), input.Probe); e != nil {
						return e
					}
				}
				if state != "rate_limited" {
					until = 0
				}
				res, e := q.tx.Exec("UPDATE tracker_polls SET status=?,cursor=?,until_time=?,updated=?"+pollScope+" AND probe=? AND attempt=? AND status='syncing' AND until_time>?",
					state, cursor, until, q.now, q.w, q.p, p.Version, g.Actor, g.pin(), input.Probe, id, q.now)
				if e != nil {
					return e
				}
				if n, _ := res.RowsAffected(); n != 1 {
					return domain.ErrStale
				}
				return q.emit(0, "tracker_sync", "intake", state, domain.Key(g.pin(), input.Probe, id, state))
			})
		}
		e := save(err)
		// A conflicting equal-time revision rolls back the whole page.
		if errors.Is(e, domain.ErrConflict) || errors.Is(e, tracker.Malformed) {
			return save(e)
		}
		return e
	}
	return object{"sync_id": id, "next": "check_sync"}, nil
}

func providerStatus(err error, now int64) (string, int64) {
	var rate tracker.RetryAfter
	switch {
	case err == nil:
		return "verified", 0
	case errors.As(err, &rate):
		// The receipt time was truncated to whole seconds.
		return "rate_limited", now + 2 + int64((max(rate.Delay, time.Second)-1)/time.Second)
	case errors.Is(err, domain.ErrStale):
		return "scope_changed", now + 600
	case errors.Is(err, tracker.Denied), errors.Is(err, tracker.NotFound), errors.Is(err, domain.ErrDenied):
		return "check_access", now + 600
	case errors.Is(err, domain.ErrConflict):
		return "revision_conflict", 0
	case errors.Is(err, tracker.Malformed), errors.Is(err, domain.ErrInvalid):
		return "invalid_response", 0
	default:
		return "unavailable", 0
	}
}

// No provider call on refresh. The cursor is server-private. Offset only
// paginates previously verified summaries belonging to this actor and policy.
func trackerSync(q *request) (any, error) {
	offset := 0
	if v := q.r.URL.RawQuery; v != "" {
		n, e := strconv.Atoi(q.r.URL.Query().Get("offset"))
		if e != nil || n < 0 || n > 1000000 || v != "offset="+strconv.Itoa(n) {
			return nil, domain.ErrInvalid
		}
		offset = n
	}
	p, e := q.plan(0)
	if e != nil {
		return nil, e
	}
	link, e := q.connection(p)
	if e != nil {
		return nil, e
	}
	items := []trackerSummary{}
	out := object{"status": link.Status, "next": link.Next, "more": false, "items": items}
	if link.Receipt == nil {
		if link.Status == "rate_limited" {
			out["retry_at"] = link.Expires
		}
		return out, nil
	}
	g, ok := q.grantFor(p)
	if !ok {
		return nil, domain.ErrDenied
	}
	s, e := q.poll(p, g)
	if e != nil {
		return nil, e
	}
	out["next"], out["status"], out["more"] = "sync_tracker", s.status, s.cursor != ""
	if s.attempt != "" {
		out["sync_id"], out["updated"] = s.attempt, s.updated
	}
	if s.status == "synced" && s.probe == link.Probe && s.updated <= q.now && s.updated+previewLifetime > q.now {
		out["import_until"] = min(link.Expires, s.updated+previewLifetime)
	}
	if s.status == "syncing" {
		if s.until <= q.now {
			out["status"] = "interrupted"
		} else {
			out["next"] = "check_sync"
		}
	} else if s.cursor != "" {
		out["next"] = "sync_next_page"
	}
	rows, e := q.tx.Query("SELECT native,summary FROM tracker_items"+pollScope+" ORDER BY modified DESC,native LIMIT 51 OFFSET ?", q.w, q.p, p.Version, g.Actor, g.pin(), offset)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var data []byte
		if e = rows.Scan(&id, &data); e != nil {
			return nil, e
		}
		if len(items) == 50 {
			out["next_offset"] = offset + 50
			break
		}
		var item trackerSummary
		if domain.Strict(data, &item) != nil || item.ID != id || !item.valid(g) {
			return nil, domain.ErrCorrupt
		}
		items = append(items, item)
	}
	out["items"] = items
	return out, rows.Err()
}
