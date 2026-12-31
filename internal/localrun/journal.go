package localrun

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"syscall"
	"time"

	_ "github.com/mattn/go-sqlite3"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/pilot"
)

type Decision struct {
	Actor   string `json:"actor"`
	Subject string `json:"subject"`
	Version int    `json:"version"`
	Expires int64  `json:"expires"`
	At      int64  `json:"at"`
}
type Check struct {
	Request string `json:"request"`
	Code    int    `json:"status"`
	Digest  string `json:"digest"`
	Elapsed int64  `json:"elapsed_ms"`
}
type Launch struct {
	Address  string  `json:"address,omitempty"`
	Deadline int64   `json:"deadline,omitempty"`
	Checks   []Check `json:"checks,omitempty"`
	Closed   bool    `json:"closed"`
}
type Ticket struct {
	ID        string           `json:"id"`
	Profile   ProfileInfo      `json:"profile"`
	Creator   string           `json:"creator"`
	Revision  int              `json:"revision"`
	Version   int              `json:"version"`
	Stage     string           `json:"stage"`
	At        int64            `json:"created"`
	Updated   int64            `json:"updated"`
	Expires   int64            `json:"expires,omitempty"`
	Doc       Document         `json:"design"`
	Approval  *Decision        `json:"approval,omitempty"`
	Candidate *pilot.Candidate `json:"candidate,omitempty"`
	Build     *pilot.Receipt   `json:"build,omitempty"`
	Binary    string           `json:"binary,omitempty"`
	QA        *pilot.Receipt   `json:"qa,omitempty"`
	Package   string           `json:"package,omitempty"`
	Image     *ValidationImage `json:"validation_image,omitempty"`
	Service   *ServiceImage    `json:"service_image,omitempty"`
	Release   *Decision        `json:"release,omitempty"`
	Launch    Launch           `json:"launch"`
	Attempt   int              `json:"attempt"`
	Problem   string           `json:"problem,omitempty"`
}

func (t Ticket) subject() string {
	return domain.Key("local.subject.v1", t)
}

func (t Ticket) verifyReview() (review, error) {
	r, err := reviewFrom(t.Profile, t.Doc.Draft, t.ID, t.Revision, time.UnixMilli(t.At).UTC(), t.Doc.Origin)
	if err != nil || domain.Key(t.Doc) != domain.Key(r.doc) {
		return review{}, domain.ErrCorrupt
	}
	return r, nil
}

type Event struct {
	Sequence int64  `json:"sequence"`
	ID       string `json:"ticket"`
	Version  int    `json:"version"`
	Revision int    `json:"revision"`
	At       int64  `json:"at"`
	Actor    string `json:"actor"`
	Action   string `json:"action"`
	Stage    string `json:"stage"`
	Subject  string `json:"subject"`
	Previous string `json:"previous,omitempty"`
	Hash     string `json:"hash"`
}

func (e Event) digest(workspace string) string {
	e.Hash = ""
	return domain.Key("local.event.v1", workspace, e)
}

type journal struct {
	root    string
	dir     *os.File
	db      *sql.DB
	profile ProfileInfo
	hosted  *hostedBundle
}

const schema = `
 PRAGMA application_id=1296780337;
 PRAGMA user_version=1;
 CREATE TABLE installation(id TEXT NOT NULL PRIMARY KEY, profile TEXT NOT NULL);
 CREATE TABLE events(seq INTEGER PRIMARY KEY, ticket TEXT NOT NULL, version INTEGER NOT NULL, record BLOB NOT NULL, snapshot BLOB NOT NULL, UNIQUE(ticket, version));
 CREATE TABLE deliveries(actor TEXT NOT NULL, k TEXT NOT NULL, fingerprint TEXT NOT NULL, ticket TEXT NOT NULL, PRIMARY KEY(actor,k));
 CREATE TABLE objects(digest TEXT PRIMARY KEY, content BLOB NOT NULL);
 CREATE TRIGGER fixed_events BEFORE UPDATE ON events BEGIN SELECT RAISE(ABORT,'immutable event'); END;
 CREATE TRIGGER keep_events BEFORE DELETE ON events BEGIN SELECT RAISE(ABORT,'immutable event'); END;
`

func nonce() string {
	var b [24]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}

func isPrivate(info os.FileInfo, dir bool) bool {
	if info == nil || info.Mode().Perm()&0077 != 0 {
		return false
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && st.Uid == uint32(os.Getuid()) && (dir && info.IsDir() || !dir && info.Mode().IsRegular() && st.Nlink == 1)
}

func openJournal(root, operator, base string) (*journal, error) {
	if !filepath.IsAbs(root) || root != filepath.Clean(root) || !domain.SHA(operator) || !domain.SHA(base) {
		return nil, domain.ErrInvalid
	}
	hosted, err := archivedChecks(HostedArchive, operator)
	if err != nil {
		return nil, err
	}
	if err := os.Mkdir(root, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	st, err := os.Lstat(root)
	if err != nil || !isPrivate(st, true) {
		return nil, domain.ErrDenied
	}
	dir, err := os.Open(root)
	if err != nil {
		return nil, err
	}
	j := &journal{dir: dir, root: root, hosted: hosted}
	ok := false
	defer func() {
		if !ok {
			j.close()
		}
	}()
	if err = syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return nil, domain.ErrBusy
	}
	path := filepath.Join(root, "journal.sqlite")
	info, err := os.Lstat(path)
	fresh := errors.Is(err, os.ErrNotExist)
	if fresh {
		entries, e := os.ReadDir(root)
		if e != nil || len(entries) != 0 {
			return nil, domain.ErrDenied
		}
		dbf, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
		if e != nil {
			return nil, e
		}
		if e = dbf.Close(); e != nil {
			return nil, e
		}
	} else if err != nil || !isPrivate(info, false) {
		return nil, domain.ErrDenied
	}
	for _, suffix := range []string{"-journal", "-wal", "-shm"} {
		f, e := os.Lstat(path + suffix)
		if !errors.Is(e, os.ErrNotExist) && (e != nil || !isPrivate(f, false)) {
			return nil, domain.ErrDenied
		}
	}
	u := url.URL{Scheme: "file", Path: path, RawQuery: "mode=rw&_busy_timeout=3000&_synchronous=FULL&_txlock=immediate&_foreign_keys=on"}
	db, err := sql.Open("sqlite3", u.String())
	if err != nil {
		return nil, err
	}
	j.db = db
	db.SetMaxOpenConns(1)
	if _, err = db.Exec("PRAGMA trusted_schema=OFF"); err != nil {
		return nil, err
	}
	if fresh {
		tx, e := db.Begin()
		if e != nil {
			return nil, e
		}
		defer tx.Rollback()
		if _, e = tx.Exec(schema + sourceSchema); e != nil {
			return nil, e
		}
		if _, e = tx.Exec("INSERT INTO installation VALUES(?,?)", "local-"+nonce()[:20], Profile); e != nil {
			return nil, e
		}
		if e = tx.Commit(); e != nil {
			return nil, e
		}
	}
	var id, contract, integrity string
	var app, ver int
	if db.QueryRow("PRAGMA application_id").Scan(&app) != nil || app != 1296780337 ||
		db.QueryRow("PRAGMA user_version").Scan(&ver) != nil || ver != 1 ||
		db.QueryRow("PRAGMA quick_check").Scan(&integrity) != nil || integrity != "ok" ||
		db.QueryRow("SELECT id,profile FROM installation").Scan(&id, &contract) != nil || !domain.ID(id) || contract != Profile {
		return nil, domain.ErrCorrupt
	}
	j.profile = profile(id, operator, base)
	if err = j.audit(); err != nil {
		return nil, err
	}
	if !fresh {
		tx, e := db.Begin()
		if e != nil {
			return nil, e
		}
		defer tx.Rollback()
		if _, e = tx.Exec(sourceSchema); e != nil {
			return nil, e
		}
		if e = j.auditSources(tx); e != nil {
			return nil, e
		}
		if e = tx.Commit(); e != nil {
			return nil, e
		}
	}
	ok = true
	return j, nil
}

func (j *journal) close() {
	if j.db != nil {
		j.db.Close()
	}
	if j.dir != nil {
		j.dir.Close()
	}
}

type query interface {
	QueryRow(string, ...any) *sql.Row
	Query(string, ...any) (*sql.Rows, error)
}

const fields = "seq,ticket,version,record,snapshot"

func readRow(row interface{ Scan(...any) error }, workspace string) (Ticket, Event, error) {
	var seq int64
	var id string
	var version int
	var rec, snapshot []byte
	var t Ticket
	var e Event
	if err := row.Scan(&seq, &id, &version, &rec, &snapshot); err != nil {
		return Ticket{}, Event{}, err
	}
	if domain.Strict(rec, &e) != nil || domain.Strict(snapshot, &t) != nil ||
		seq != e.Sequence || t.ID != id || t.Version != version || t.Profile.Workspace != workspace ||
		!ticketPattern.MatchString(id) || t.ID != e.ID || t.Profile.Project != project || t.Profile.Contract != Profile || t.Creator != creator ||
		t.Revision != e.Revision || t.Version != e.Version || t.Updated != e.At || t.Stage != e.Stage || t.subject() != e.Subject || e.digest(workspace) != e.Hash {
		return Ticket{}, Event{}, domain.ErrCorrupt
	}
	return t, e, nil
}
func (j *journal) head(q query, id string) (Ticket, Event, error) {
	if !ticketPattern.MatchString(id) {
		return Ticket{}, Event{}, domain.ErrInvalid
	}
	return readRow(q.QueryRow("SELECT "+fields+" FROM events WHERE ticket=? ORDER BY version DESC LIMIT 1", id), j.profile.Workspace)
}

// The chain makes truncated revisions and mismatched snapshots detectable.
// It is an integrity check, not an external signature or provider identity.
func (j *journal) audit() error {
	rows, err := j.db.Query("SELECT " + fields + " FROM events ORDER BY seq")
	if err != nil {
		return err
	}
	defer rows.Close()
	heads := map[string]Event{}
	var last int64
	for rows.Next() {
		_, e, err := readRow(rows, j.profile.Workspace)
		if err != nil {
			return err
		}
		prev := heads[e.ID]
		if e.Sequence != last+1 || e.Previous != prev.Hash || e.Version != prev.Version+1 || e.Revision < prev.Revision || e.Revision > prev.Revision+1 || e.Revision == 0 {
			return domain.ErrCorrupt
		}
		heads[e.ID] = e
		last = e.Sequence
	}
	return rows.Err()
}

func seqOf(q query) (int64, error) {
	var n int64
	err := q.QueryRow("SELECT coalesce(max(seq),0) FROM events").Scan(&n)
	return n, err
}

type change struct {
	tx      *sql.Tx
	j       *journal
	current Ticket
	last    Event
	now     int64
}

func (j *journal) begin(ctx context.Context, id string, now int64) (*change, error) {
	tx, err := j.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	c := &change{tx: tx, j: j, now: now}
	if id != "" {
		if c.current, c.last, err = j.head(tx, id); err != nil {
			tx.Rollback()
			return nil, err
		}
	}
	return c, nil
}
func (c *change) nextID() (string, error) {
	var total int
	if err := c.tx.QueryRow("SELECT count(*) FROM events WHERE version=1").Scan(&total); err != nil {
		return "", err
	}
	if total >= 200 {
		return "", domain.ErrBudget
	}
	return fmt.Sprintf("LAB-%d", total+1), nil
}
func (c *change) record(t *Ticket, actor, action, stage string) error {
	if t.Profile.Workspace != c.j.profile.Workspace || t.Version != c.last.Version || t.Creator != creator || c.last.ID != "" && c.last.ID != t.ID ||
		t.Revision < c.last.Revision || t.Revision > c.last.Revision+1 || t.Revision < 1 || !ticketPattern.MatchString(t.ID) {
		return domain.ErrConflict
	}
	seq, err := seqOf(c.tx)
	if err != nil {
		return err
	}
	t.Version++
	t.Stage = stage
	t.Updated = c.now
	e := Event{Sequence: seq + 1, ID: t.ID, Version: t.Version, Revision: t.Revision, At: t.Updated, Actor: actor, Action: action, Stage: stage, Subject: t.subject(), Previous: c.last.Hash}
	e.Hash = e.digest(t.Profile.Workspace)
	r, err := json.Marshal(e)
	if err != nil {
		return err
	}
	data, err := json.Marshal(t)
	if err != nil || len(data) > 128<<10 {
		return domain.ErrInvalid
	}
	if _, err = c.tx.Exec("INSERT INTO events VALUES(?,?,?,?,?)", e.Sequence, t.ID, t.Version, r, data); err != nil {
		return err
	}
	c.last = e
	c.current = *t
	return nil
}
func (c *change) put(data []byte) error {
	if len(data) == 0 || len(data) > 48<<20 {
		return domain.ErrInvalid
	}
	pin := domain.Hash(data)
	if _, err := c.tx.Exec("INSERT OR IGNORE INTO objects VALUES(?,?)", pin, data); err != nil {
		return err
	}
	_, err := object(c.tx, pin)
	return err
}
func object(q query, pin string) ([]byte, error) {
	if !domain.Digest(pin) {
		return nil, domain.ErrInvalid
	}
	var b []byte
	if q.QueryRow("SELECT content FROM objects WHERE digest=?", pin).Scan(&b) != nil || len(b) == 0 || len(b) > 48<<20 || domain.Hash(b) != pin {
		return nil, domain.ErrCorrupt
	}
	return b, nil
}
