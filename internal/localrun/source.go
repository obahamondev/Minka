package localrun

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/tracker"
)

// This additive schema lives only in the separate, local exercise DB.
// Import identity is immutable. Grant generation and issue revision are
// different fences: reconnecting never renews a prior decision.
const sourceSchema = `
 CREATE TABLE IF NOT EXISTS source_events(
   seq INTEGER PRIMARY KEY, provider TEXT NOT NULL, version INTEGER NOT NULL, record BLOB NOT NULL,
   UNIQUE(provider,version));
 CREATE TABLE IF NOT EXISTS source_deliveries(
   k TEXT PRIMARY KEY, fingerprint TEXT NOT NULL, outcome TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS source_hooks(
   provider TEXT NOT NULL, delivery TEXT NOT NULL, revision TEXT NOT NULL,
   PRIMARY KEY(provider,delivery));
 CREATE TABLE IF NOT EXISTS source_imports(
   provider TEXT NOT NULL, native TEXT NOT NULL, ticket TEXT UNIQUE NOT NULL,
   PRIMARY KEY(provider,native));
 CREATE TRIGGER IF NOT EXISTS fixed_source_events BEFORE UPDATE ON source_events BEGIN SELECT RAISE(ABORT,'immutable source'); END;
 CREATE TRIGGER IF NOT EXISTS keep_source_events BEFORE DELETE ON source_events BEGIN SELECT RAISE(ABORT,'immutable source'); END;
`

const sourceTTL = 45 * time.Minute

type Origin struct {
	Mode     string `json:"mode"`
	Provider string `json:"provider"`
	Scope    string `json:"scope"`
	Resource string `json:"resource"`
	Native   string `json:"native"`
	External string `json:"external"`
	Raw      string `json:"raw_state"`
	State    string `json:"state"`
	Revision string `json:"revision"`
	Content  string `json:"content"`
	Grant    int    `json:"grant"`
	Serial   int    `json:"serial"`
	Updated  int64  `json:"updated"`
}
type Source struct {
	Target   mapping  `json:"target"`
	Version  int      `json:"version"`
	Origin   *Origin  `json:"origin,omitempty"`
	Draft    *Draft   `json:"draft,omitempty"`
	Reads    []string `json:"reads,omitempty"`
	Access   string   `json:"access"`
	Expires  int64    `json:"expires,omitempty"`
	Retry    int64    `json:"retry_at,omitempty"`
	Observed int64    `json:"observed,omitempty"`
	Last     string   `json:"last,omitempty"`
	Hooks    int      `json:"hooks"`
	Ticket   string   `json:"ticket,omitempty"`
}
type sourceEvent struct {
	Source   Source `json:"source"`
	Seq      int64  `json:"seq"`
	At       int64  `json:"at"`
	Previous string `json:"previous"`
	Hash     string `json:"hash"`
}

func (s sourceEvent) digest(workspace string) string {
	s.Hash = ""
	return domain.Key("local.source.v1", workspace, creator, s)
}

type SourceCommand struct {
	Key       string `json:"key"`
	Workspace string `json:"workspace"`
	Mode      string `json:"mode"`
	Provider  string `json:"provider"`
	Version   int    `json:"version"`
	Action    string `json:"action"`
}
type SourceResult struct {
	Replay  bool   `json:"replay"`
	Outcome string `json:"outcome"`
}

func (s Source) readable(at int64) bool {
	return s.Access == "reading" && s.Origin != nil && at < s.Expires
}
func (s Source) current(pin *Origin, d Draft, at int64) error {
	if !s.readable(at) {
		return domain.ErrDenied
	}
	if s.Retry != 0 {
		return domain.ErrWait
	}
	if pin == nil || *pin != *s.Origin || s.Draft == nil || *s.Draft != d || s.Origin.State != "ready" {
		return domain.ErrStale
	}
	return nil
}
func (s Source) fixture(base string) mockFeed {
	m := mockFeed{mapping: s.Target, base: base, ephemeral: nonce()}
	if s.Origin != nil {
		m.serial = s.Origin.Serial
		m.modified = s.Origin.Updated
		m.closed = s.Origin.State == "closed"
	}
	return m
}
func (o Origin) valid(d Draft) bool {
	p, ok := catalog(o.Provider)
	m := mockFeed{mapping: p, serial: o.Serial}
	return ok && o.Mode == "synthetic" && p.Native == o.Native && p.External == o.External && p.Scope == o.Scope && p.Resource == o.Resource &&
		o.State == "ready" && o.Grant > 0 && o.Serial > 0 && o.Updated > 0 && domain.ID(o.Revision) && domain.Digest(o.Content) && m.draft() == d
}
func (j *journal) lastSource(q query, p mapping) (sourceEvent, error) {
	var b []byte
	var v int
	var seq int64
	err := q.QueryRow("SELECT seq,version,record FROM source_events WHERE provider=? ORDER BY version DESC LIMIT 1", p.Provider).Scan(&seq, &v, &b)
	if errors.Is(err, sql.ErrNoRows) {
		return sourceEvent{Source: Source{Target: p, Access: "disconnected"}}, nil
	}
	var event sourceEvent
	if err != nil || domain.Strict(b, &event) != nil || event.Seq != seq || event.Source.Version != v || event.Source.Target != p ||
		event.Hash != event.digest(j.profile.Workspace) || event.Source.Origin == nil || event.Source.Draft == nil {
		return sourceEvent{}, domain.ErrCorrupt
	}
	return event, nil
}
func (j *journal) source(q query, provider string, now int64) (Source, error) {
	p, ok := catalog(provider)
	if !ok {
		return Source{}, domain.ErrInvalid
	}
	ev, err := j.lastSource(q, p)
	if err != nil {
		return Source{}, err
	}
	s := ev.Source
	if ev.At > now {
		return Source{}, domain.ErrStale
	}
	if s.Access == "reading" && now >= s.Expires {
		s.Access = "expired"
	}
	err = q.QueryRow("SELECT ticket FROM source_imports WHERE provider=? AND native=?", provider, p.Native).Scan(&s.Ticket)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Source{}, err
	}
	return s, nil
}

func (j *journal) checkSource(q query, pin *Origin, d Draft, id string, at int64) error {
	if pin == nil {
		return nil
	}
	if !pin.valid(d) {
		return domain.ErrDenied
	}
	s, err := j.source(q, pin.Provider, at)
	if err != nil {
		return err
	}
	if s.Ticket != id {
		return domain.ErrConflict
	}
	return s.current(pin, d, at)
}

// Keep event sequence numbers stable for previously issued receipts. SSE
// checkpoints include both ordered logs and always trigger a scoped snapshot.
func cursorOf(q query) (int64, error) {
	var seq int64
	err := q.QueryRow("SELECT (SELECT coalesce(max(seq),0) FROM events)+(SELECT coalesce(max(seq),0) FROM source_events)").Scan(&seq)
	return seq, err
}

// Verify the source log independently before any connection can resume.
// A missing binding may not turn a previously imported ticket into a
// second local ticket after a restart.
func (j *journal) auditSources(tx *sql.Tx) error {
	rows, err := tx.Query("SELECT seq,provider,version,record FROM source_events ORDER BY seq")
	if err != nil {
		return err
	}
	defer rows.Close()
	last := map[string]sourceEvent{}
	var count int64
	for rows.Next() {
		var seq int64
		var name string
		var version int
		var data []byte
		if err = rows.Scan(&seq, &name, &version, &data); err != nil {
			return err
		}
		var event sourceEvent
		p, ok := catalog(name)
		prev := last[name]
		count++
		if !ok || domain.Strict(data, &event) != nil || seq != count || seq != event.Seq || event.Source.Target != p ||
			version != event.Source.Version || version != prev.Source.Version+1 || event.Previous != prev.Hash ||
			event.At < prev.At || event.Hash != event.digest(j.profile.Workspace) || event.Source.Origin == nil ||
			event.Source.Origin.Native != p.Native || event.Source.Origin.Mode != "synthetic" || event.Source.Draft == nil {
			return domain.ErrCorrupt
		}
		last[name] = event
	}
	if err = rows.Err(); err != nil {
		return err
	}
	rows.Close()
	tickets, err := j.heads(tx)
	if err != nil {
		return err
	}
	imports := 0
	for _, t := range tickets {
		if o := t.Doc.Origin; o != nil {
			imports++
			var id string
			if !o.valid(t.Doc.Draft) || last[o.Provider].Source.Version < 1 ||
				tx.QueryRow("SELECT ticket FROM source_imports WHERE provider=? AND native=?", o.Provider, o.Native).Scan(&id) != nil || id != t.ID {
				return domain.ErrCorrupt
			}
		}
	}
	var n int
	if tx.QueryRow("SELECT count(*) FROM source_imports").Scan(&n) != nil || n != imports {
		return domain.ErrCorrupt
	}
	return nil
}

func (c *change) updateSource(ctx context.Context, a SourceCommand, s *Source) (string, error) {
	m := s.fixture(c.j.profile.Base)
	grant := 0
	if s.Origin != nil {
		grant = s.Origin.Grant
	}
	switch a.Action {
	case "connect":
		if s.readable(c.now) {
			return "", domain.ErrConflict
		}
		grant++
		s.Expires = c.now + sourceTTL.Milliseconds()
		s.Access = "reading"
		if s.Origin == nil {
			m.modified = c.now
			m.serial = 1
		}
	case "revoke", "expire":
		if s.Origin == nil || s.Access == "revoked" {
			return "", domain.ErrDenied
		}
		s.Access = "revoked"
		if a.Action == "expire" {
			s.Access = "expired"
		}
		s.Expires = c.now
		return s.Access, nil
	case "refresh", "deliver", "change", "close", "reopen", "throttle":
		if !s.readable(c.now) {
			return "", domain.ErrDenied
		}
	default:
		return "", domain.ErrInvalid
	}
	if c.now < s.Retry {
		return "", domain.ErrWait
	}
	switch a.Action {
	case "change", "close", "reopen":
		if (m.closed && a.Action != "reopen") || (!m.closed && a.Action == "reopen") {
			return "", domain.ErrConflict
		}
		m.closed = a.Action == "close"
		m.serial++
		m.modified = max(c.now, m.modified+1)
	case "throttle":
		m.limited = true
	}
	conn, item, delivery, err := m.observe(ctx, time.UnixMilli(c.now).UTC(), a.Action == "deliver")
	var limited tracker.RetryAfter
	if m.limited && errors.As(err, &limited) {
		s.Retry = c.now + limited.Delay.Milliseconds()
		return "rate_limited", nil
	}
	if err != nil {
		return "", err
	}
	pin := Origin{Mode: "synthetic", Provider: m.Provider, Scope: m.Scope, Resource: conn.Resource, Native: item.Native, External: item.External, Raw: item.SourceState,
		State: item.State, Grant: grant, Serial: m.serial, Content: item.ContentRevision(), Revision: item.Revision, Updated: m.modified}
	outcome := "observed"
	if s.Origin != nil && *s.Origin == pin {
		outcome = "unchanged"
	}
	if delivery != "" {
		var saved string
		revision := domain.Key(pin.Content, pin.Revision, m.serial)
		err = c.tx.QueryRow("SELECT revision FROM source_hooks WHERE provider=? AND delivery=?", m.Provider, delivery).Scan(&saved)
		if err == nil {
			if saved != revision {
				return "", domain.ErrConflict
			}
			return "duplicate", nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return "", err
		}
		if _, err = c.tx.Exec("INSERT INTO source_hooks VALUES(?,?,?)", m.Provider, delivery, revision); err != nil {
			return "", err
		}
		s.Hooks++
		outcome = "received"
	}
	draft := m.draft()
	s.Draft = &draft
	s.Origin = &pin
	s.Reads = conn.Capabilities
	s.Observed = c.now
	s.Retry = 0
	return outcome, nil
}

func (c *change) fenceSource(s Source) (string, error) {
	var id string
	err := c.tx.QueryRow("SELECT ticket FROM source_imports WHERE provider=? AND native=?", s.Target.Provider, s.Target.Native).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	t, ev, err := c.j.head(c.tx, id)
	if err != nil {
		return "", err
	}
	if t.Doc.Origin == nil {
		return "", domain.ErrCorrupt
	}
	if s.Access == "reading" && s.Origin != nil && *t.Doc.Origin == *s.Origin {
		return "", nil
	}
	if t.Stage == queued {
		c.current, c.last = t, ev
		return "", c.returnToReview(t, controller, "queue_source")
	}
	switch t.Stage {
	case awaiting, developing, building, verifying, packing, staged, interrupted, starting, probing, live:
	default:
		return "", nil
	}
	c.current, c.last = t, ev
	stage := canceled
	if t.Stage == starting || t.Stage == probing || t.Stage == live {
		stage = stopping
	}
	t.Problem = "source_changed"
	if s.Access != "reading" {
		t.Problem = "source_" + s.Access
	}
	if err = c.record(&t, controller, t.Problem, stage); err != nil {
		return "", err
	}
	return id, nil
}

// Serialize a source change with ticket and release admission. Cancel any
// active process only after the new source and its fence commit together.
func (e *engine) sourceAction(ctx context.Context, actor string, a SourceCommand, at int64) (SourceResult, error) {
	var none SourceResult
	e.mu.Lock()
	defer e.mu.Unlock()
	j := e.j
	target, ok := catalog(a.Provider)
	if !ok || actor != creator || a.Mode != "synthetic" || a.Workspace != j.profile.Workspace || !keyPattern.MatchString(a.Key) {
		return none, domain.ErrDenied
	}
	if e.closing {
		return none, domain.ErrBusy
	}
	c, err := j.begin(ctx, "", at)
	if err != nil {
		return none, err
	}
	defer c.tx.Rollback()
	fp := domain.Key("local.source-command.v1", actor, a)
	var saved, outcome string
	err = c.tx.QueryRow("SELECT fingerprint,outcome FROM source_deliveries WHERE k=?", a.Key).Scan(&saved, &outcome)
	if err == nil {
		if saved != fp {
			return none, domain.ErrConflict
		}
		return SourceResult{true, outcome}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return none, err
	}
	var used int
	if err = c.tx.QueryRow("SELECT count(*) FROM source_deliveries").Scan(&used); err != nil {
		return none, err
	}
	if used >= 6000 {
		return none, domain.ErrBudget
	}
	current, err := j.lastSource(c.tx, target)
	if err != nil {
		return none, err
	}
	s := current.Source
	if a.Version != s.Version || current.At > at {
		return none, domain.ErrStale
	}
	if s.Version >= 1000 {
		return none, domain.ErrBudget
	}
	outcome, err = c.updateSource(ctx, a, &s)
	if err != nil {
		return none, err
	}
	var stop string
	if outcome != "duplicate" {
		s.Version++
		s.Last = a.Action
		var seq int64
		if err = c.tx.QueryRow("SELECT coalesce(max(seq),0)+1 FROM source_events").Scan(&seq); err != nil {
			return none, err
		}
		ev := sourceEvent{Source: s, Seq: seq, At: at, Previous: current.Hash}
		ev.Hash = ev.digest(j.profile.Workspace)
		raw, err := json.Marshal(ev)
		if err != nil {
			return none, err
		}
		if _, err = c.tx.Exec("INSERT INTO source_events VALUES(?,?,?,?)", seq, a.Provider, s.Version, raw); err != nil {
			return none, err
		}
		stop, err = c.fenceSource(s)
		if err != nil {
			return none, err
		}
	}
	if _, err = c.tx.Exec("INSERT INTO source_deliveries VALUES(?,?,?)", a.Key, fp, outcome); err != nil {
		return none, err
	}
	if err = c.tx.Commit(); err != nil {
		return none, domain.ErrUnknown
	}
	if stop != "" && stop == e.busy && e.cancel != nil {
		e.cancel()
	}
	e.signal()
	return SourceResult{false, outcome}, nil
}
