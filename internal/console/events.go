package console

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
)

// A hint contains no event, identifier, cursor or permission. Every wake-up
// returns to the normal authenticated SQL read. Keep the timer for changes
// made by the CLI and for session expiry. Registration is bounded by streams.
type streamScope struct{ workspace, project string }

func (c *Server) watchProject(w, p string) (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	// Recheck once after registration in case a commit landed between the
	// initial authenticated batch and opening this stream.
	ch <- struct{}{}
	c.mu.Lock()
	if c.wakes == nil {
		c.wakes = make(map[chan struct{}]streamScope)
	}
	c.wakes[ch] = streamScope{w, p}
	c.mu.Unlock()
	return ch, func() {
		c.mu.Lock()
		delete(c.wakes, ch)
		c.mu.Unlock()
	}
}

func (c *Server) wakeProject(w, p string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for ch, s := range c.wakes {
		if s.workspace == w && (s.project == p || p == "") {
			select {
			case ch <- struct{}{}:
			default:
			}
		}
	}
}

type Event struct {
	Workspace string `json:"workspace"`
	Project   string `json:"project"`
	Sequence  int64  `json:"sequence"`
	Ticket    string `json:"ticket,omitempty"`
	Revision  int64  `json:"revision,omitempty"`
	Kind      string `json:"kind"`
	Phase     string `json:"phase"`
	State     string `json:"state"`
	Level     string `json:"level"`
	Actor     string `json:"actor"`
	Occurred  int64  `json:"occurred"`
	Subject   string `json:"subject"`
}

func (q *request) emit(rev int64, kind, phase, state, subject string) error {
	if !domain.Digest(subject) || !domain.ID(kind) || !domain.ID(state) || !domain.ID(phase) || q.p == "" || q.w == "" || (rev > 0) != (q.t != "") {
		return domain.ErrInvalid
	}
	var seq int64
	if e := q.tx.QueryRow("UPDATE projects SET sequence=sequence+1 WHERE workspace=? AND id=? RETURNING sequence", q.w, q.p).Scan(&seq); e != nil {
		return e
	}
	_, e := q.tx.Exec("INSERT INTO events VALUES(?,?,?,?,?,?,?,?,?,?,?)", q.w, q.p, seq, q.t, rev, kind, phase, state, q.who.User.ID, q.now, subject)
	if e == nil {
		q.changed = true
		// The outer handler transfers this commitment only after the
		// transaction succeeds. Never accept observations in a request.
		if (kind == "tracker_checked" && state == "verified") || (kind == "tracker_sync" &&
			(state == "synced" || (state == "check_access" && q.c.bindings.readerSession() != nil))) ||
			(kind == "issue_delivery" && state == "verified") || (kind == "tracker_issue_imported" && state == "read_import") {
			q.auditBinding = q.trackerAnchor(kind, subject, q.now)
		}
	}
	return e
}

func (q *request) cursor(n int64) string { return q.w + "." + q.p + "." + strconv.FormatInt(n, 10) }
func (q *request) parseCursor(v string) (int64, error) {
	if v == "" {
		return 0, nil
	}
	prefix := q.w + "." + q.p + "."
	n, e := strconv.ParseInt(strings.TrimPrefix(v, prefix), 10, 64)
	if e != nil || n < 0 || v != q.cursor(n) {
		return 0, errCursor
	}
	return n, nil
}
func (q *request) eventBatch(n int64) ([]Event, error) {
	var high int64
	if e := q.tx.QueryRow("SELECT sequence FROM projects WHERE workspace=? AND id=?", q.w, q.p).Scan(&high); e != nil {
		return nil, e
	}
	if n > high {
		return nil, errCursor
	}
	rows, e := q.tx.Query(`SELECT sequence,ticket,revision,kind,phase,state,actor,occurred,subject
 FROM events WHERE workspace=? AND project=? AND sequence>? ORDER BY sequence LIMIT 128`, q.w, q.p, n)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		v := Event{Workspace: q.w, Project: q.p}
		if e = rows.Scan(&v.Sequence, &v.Ticket, &v.Revision, &v.Kind, &v.Phase, &v.State, &v.Actor, &v.Occurred, &v.Subject); e != nil {
			return nil, e
		}
		if v.Sequence != n+1 {
			return nil, errCursor
		}
		n++
		v.Level = eventLevel(v.Kind, v.State)
		out = append(out, v)
	}
	if n < high && len(out) < 128 {
		return nil, errCursor
	}
	return out, rows.Err()
}

// The Last-Event-ID header wins over an initial cursor on EventSource
// reconnect. Revalidate both the session and the membership at each read.
// No database lock is held when emitting a frame or waiting for new data.
func (c *Server) events(w http.ResponseWriter, r *http.Request) {
	vals := r.URL.Query()
	if r.Method != "GET" || len(vals["cursor"]) > 1 || len(vals["once"]) > 1 || len(r.Header.Values("Last-Event-ID")) > 1 {
		fail(w, domain.ErrInvalid)
		return
	}
	q := request{c: c, r: r, w: r.PathValue("workspace"), p: r.PathValue("project")}
	raw := r.Header.Get("Last-Event-ID")
	if raw == "" {
		raw = vals.Get("cursor")
	}
	once := vals.Get("once") == "1"
	var next int64
	var hint <-chan struct{}
	first := true
	last := time.Time{}
	end := time.Now().Add(15 * time.Minute)
	rc := http.NewResponseController(w)
	for time.Now().Before(end) {
		var batch []Event
		e := c.s.write(r.Context(), func(tx *sql.Tx) error {
			var e error
			q.tx = tx
			q.now = c.s.now().Unix()
			if q.who, e = authenticate(tx, r, q.now); e != nil {
				return e
			}
			if limit := c.bindings.readerSession(); limit != nil && (q.who.User.ID != limit.grant.Actor || !limit.grant.active(q.now)) {
				return domain.ErrDenied
			}
			if e = q.authorize("viewer"); e != nil {
				return e
			}
			if first {
				if next, e = q.parseCursor(raw); e != nil {
					return e
				}
			}
			batch, e = q.eventBatch(next)
			return e
		})
		if e != nil {
			if first {
				fail(w, e)
			} else if e == errCursor {
				_, _ = fmt.Fprint(w, "event: reset\ndata: {}\n\n")
				_ = rc.Flush()
			}
			return
		}
		if first {
			if !c.allow("stream:"+q.who.User.ID, 60) {
				fail(w, errLimit)
				return
			}
			select {
			case c.streams <- struct{}{}:
				defer func() { <-c.streams }()
			default:
				fail(w, errLimit)
				return
			}
			if !once {
				var stop func()
				hint, stop = c.watchProject(q.w, q.p)
				defer stop()
			}
			w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
			w.Header().Set("X-Accel-Buffering", "no")
			first = false
		}
		if len(batch) > 0 || time.Since(last) >= 15*time.Second {
			_ = rc.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if len(batch) == 0 {
				if _, e = fmt.Fprint(w, ": keepalive\n\n"); e != nil {
					return
				}
			}
			for _, v := range batch {
				data, _ := json.Marshal(v)
				if _, e = fmt.Fprintf(w, "id: %s\nevent: minka.v1\ndata: %s\n\n", q.cursor(v.Sequence), data); e != nil {
					return
				}
				next = v.Sequence
			}
			if rc.Flush() != nil {
				return
			}
			_ = rc.SetWriteDeadline(time.Time{})
			last = time.Now()
		}
		if once {
			return
		}
		if len(batch) < 128 {
			select {
			case <-r.Context().Done():
				return
			case <-hint:
			case <-time.After(time.Second):
			}
		}
	}
}
