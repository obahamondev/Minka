package console

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/guidance"
	"github.com/obahamondev/Minka/internal/store"
)

type Draft struct {
	Title        string   `json:"title"`
	Context      string   `json:"context"`
	Requirements []string `json:"requirements"`
	Criteria     []string `json:"criteria"`
}

func (d Draft) valid() bool {
	line := func(x string) bool { return clean(x, 512, false) }
	return clean(d.Title, 240, false) && clean(d.Context, 4096, true) && list(d.Requirements, 32, line) && list(d.Criteria, 32, line)
}

type Ticket struct {
	Scope         guidance.Scope `json:"scope"`
	Creator       string         `json:"creator"`
	PolicyVersion int64          `json:"policy_version"`
	Created       int64          `json:"created"`
	Digest        string         `json:"revision_digest"`
	Draft         Draft          `json:"draft"`
	State         string         `json:"admission"`
	Run           string         `json:"run_id,omitempty"`
	Updated       int64          `json:"updated"`
}

func (q *request) previewID(p Plan, d Draft) string {
	return domain.Key("console.ticket.v1", q.w, q.p, q.who.User.ID, p.Digest, d)
}
func preview(q *request) (any, error) {
	var v struct {
		Version int64 `json:"expected_version"`
		Draft   Draft `json:"draft"`
	}
	if q.decode(&v) != nil || !v.Draft.valid() {
		return nil, domain.ErrInvalid
	}
	p, e := q.plan(0)
	if e != nil {
		return nil, e
	}
	if p.Version != v.Version {
		return nil, domain.ErrStale
	}
	if p.Config.Tracker != "local" {
		return nil, domain.ErrWait
	}
	digest := q.previewID(p, v.Draft)
	expires := q.now + 900
	data, _ := json.Marshal(v.Draft)
	_, e = q.tx.Exec(`INSERT INTO previews VALUES(?,?,?,?,?,?,?) ON CONFLICT(workspace,project,author) DO UPDATE SET
 version=excluded.version,digest=excluded.digest,draft=excluded.draft,expires=excluded.expires`, q.w, q.p, q.who.User.ID, p.Version, digest, data, expires)
	return object{"digest": digest, "expires": expires, "draft": v.Draft, "version": p.Version, "tracker": "local", "workflow_digest": p.Workflow, "policy_digest": p.Digest, "will_execute": false, "max_tokens": p.Config.MaxTokens, "max_cloud_usd": 0, "next": "confirm_ticket"}, e
}
func confirm(q *request) (any, error) {
	var v struct {
		Digest string `json:"digest"`
	}
	if q.decode(&v) != nil || !domain.Digest(v.Digest) {
		return nil, domain.ErrInvalid
	}
	uid := q.who.User.ID
	reply := func(id string) object {
		return object{"workspace": q.w, "project": q.p, "ticket": id, "preview_digest": v.Digest, "next": "inspect_ticket", "accepted": true}
	}
	var prev string
	e := q.tx.QueryRow("SELECT id FROM tickets WHERE workspace=? AND project=? AND creator=? AND preview=?", q.w, q.p, uid, v.Digest).Scan(&prev)
	if e == nil {
		_, e = q.tx.Exec("DELETE FROM previews WHERE workspace=? AND project=? AND author=? AND digest=?", q.w, q.p, uid, v.Digest)
		return reply(prev), e
	}
	if !errors.Is(e, sql.ErrNoRows) {
		return nil, e
	}
	p, e := q.plan(0)
	if e != nil {
		return nil, e
	}
	var raw []byte
	e = q.tx.QueryRow("DELETE FROM previews WHERE workspace=? AND project=? AND author=? AND version=? AND digest=? AND expires>? RETURNING draft", q.w, q.p, uid, p.Version, v.Digest, q.now).Scan(&raw)
	if errors.Is(e, sql.ErrNoRows) {
		return nil, domain.ErrStale
	}
	if e != nil {
		return nil, e
	}
	var draft Draft
	if domain.Strict(raw, &draft) != nil || !draft.valid() || q.previewID(p, draft) != v.Digest {
		return nil, domain.ErrCorrupt
	}
	if p.Config.Tracker != "local" {
		return nil, domain.ErrWait
	}
	q.t = rand.Text()
	if _, e = q.tx.Exec("INSERT INTO tickets VALUES(?,?,?,?,?,?,1,?)", q.w, q.p, q.t, uid, p.Version, v.Digest, q.now); e != nil {
		return nil, e
	}
	return reply(q.t), q.addRevision(p, 1, draft, v.Digest)
}
func (q *request) addRevision(p Plan, rev int64, d Draft, approval string) error {
	if !d.valid() || !domain.Digest(approval) || p.Config.Tracker != "local" {
		return domain.ErrDenied
	}
	raw, _ := json.Marshal(d)
	digest := domain.Key("local.revision.v1", q.w, q.p, q.t, rev, p.Digest, d, approval)
	if _, e := q.tx.Exec("INSERT INTO revisions VALUES(?,?,?,?,?,?,?,?,?)", q.w, q.p, q.t, rev, q.who.User.ID, raw, digest, q.now, approval); e != nil {
		return e
	}
	if _, e := q.tx.Exec("INSERT INTO admissions(workspace,project,ticket,revision,status,updated) VALUES(?,?,?,?,'pending',?)", q.w, q.p, q.t, rev, q.now); e != nil {
		return e
	}
	return q.emit(rev, "revision_recorded", "intake", "pending", digest)
}
func (q *request) current(rev int64) (Ticket, Plan, error) {
	var t Ticket
	var raw []byte
	var approval string
	e := q.tx.QueryRow(`SELECT t.creator,t.version,t.created,r.revision,r.subject,r.draft,r.approval,a.status,COALESCE(a.run_id,''),a.updated
 FROM tickets t JOIN revisions r ON r.workspace=t.workspace AND r.project=t.project AND r.ticket=t.id
 JOIN admissions a ON a.workspace=r.workspace AND a.project=r.project AND a.ticket=r.ticket AND a.revision=r.revision
 WHERE t.workspace=? AND t.project=? AND t.id=? AND r.revision=CASE WHEN ?=0 THEN t.revision ELSE ? END`, q.w, q.p, q.t, rev, rev).Scan(
		&t.Creator, &t.PolicyVersion, &t.Created, &t.Scope.Revision, &t.Digest, &raw, &approval, &t.State, &t.Run, &t.Updated)
	if e != nil {
		return t, Plan{}, e
	}
	p, e := q.plan(t.PolicyVersion)
	if e != nil {
		return t, p, e
	}
	t.Scope.Workspace = q.w
	t.Scope.Project = q.p
	t.Scope.Ticket = q.t
	if domain.Strict(raw, &t.Draft) != nil || !t.Draft.valid() || t.Digest != domain.Key("local.revision.v1", q.w, q.p, q.t, t.Scope.Revision, p.Digest, t.Draft, approval) {
		return t, p, domain.ErrCorrupt
	}
	return t, p, nil
}

func (t Ticket) item(p Plan) domain.Item {
	i := domain.Item{
		Ref:     domain.Ref{Binding: fmt.Sprintf("local:%s:v%d", t.Scope.Project, p.Version), Native: t.Scope.Ticket},
		Project: t.Scope.Project, External: t.Scope.Ticket, Revision: fmt.Sprintf("r%d", t.Scope.Revision),
		Updated: time.Unix(t.Created, t.Scope.Revision).UTC(), Title: t.Draft.Title,
		Body:  t.Draft.Context + "\nRequirements\n- " + strings.Join(t.Draft.Requirements, "\n- ") + "\nAcceptance\n- " + strings.Join(t.Draft.Criteria, "\n- "),
		State: "ready", DependenciesKnown: true, Dispatchable: true,
	}
	return i
}

// Open only server-created private ledgers. No user-controlled filesystem
// path, checkout, issuer token or worker authority is accepted by this API.
func (s *Store) ledger(ctx context.Context, p string) (*store.DB, error) {
	if !slug.MatchString(p) || len(p) != 26 {
		return nil, domain.ErrDenied
	}
	dir := filepath.Join(s.root, "runs-"+p)
	if e := os.Mkdir(dir, 0700); e != nil && !errors.Is(e, os.ErrExist) {
		return nil, e
	}
	if !private(dir, true) {
		return nil, domain.ErrDenied
	}
	return store.SQLite(ctx, filepath.Join(dir, "state.sqlite"))
}

// Reconcile delivers already committed admission intents to the real engine
// inbox. The second commit may be lost. A replay uses the identical item,
// delivery key and policy, so SQLite returns the existing run without a turn.
func (c *Server) Reconcile(ctx context.Context, limit int) (int, error) {
	return c.reconcile(ctx, limit, "", "")
}
func (c *Server) reconcile(ctx context.Context, limit int, w, pid string) (int, error) {
	if limit < 1 || limit > 256 {
		return 0, domain.ErrInvalid
	}
	count := 0
	for count < limit {
		found := false
		e := c.s.write(ctx, func(tx *sql.Tx) error {
			q := request{tx: tx, c: c, now: c.s.now().Unix()}
			var rev int64
			e := tx.QueryRow(`SELECT workspace,project,ticket,revision FROM admissions WHERE status='pending' AND (?='' OR (workspace=? AND project=?)) ORDER BY updated,rowid LIMIT 1`, w, w, pid).Scan(&q.w, &q.p, &q.t, &rev)
			if errors.Is(e, sql.ErrNoRows) {
				return nil
			}
			if e != nil {
				return e
			}
			found = true
			t, p, e := q.current(rev)
			if e != nil {
				return e
			}
			g, e := p.Config.graph(c.graph)
			if e != nil || g.Hash() != p.Workflow || p.Config.Tracker != "local" {
				return domain.ErrDenied
			}
			db, e := c.s.ledger(ctx, q.p)
			if e != nil {
				return e
			}
			defer db.Close()
			item := t.item(p)
			profile := store.Profile{Project: q.p, Version: "console-v1", Policy: p.Digest, Base: p.Config.Base, Target: "inbox", Build: "disabled", Scenario: "intake"}
			delivery := domain.Key("admission.v1", t.Digest)
			a, e := db.Admit(ctx, item, delivery, g, profile)
			if e != nil {
				return e
			}
			if a.Stale || a.ID != domain.Key(item.Ref.Key(), domain.Key(g, profile, item)) {
				return domain.ErrStale
			}
			if _, e = tx.Exec("UPDATE admissions SET status=?,run_id=?,updated=? WHERE workspace=? AND project=? AND ticket=? AND revision=?", a.State, a.ID, q.now, q.w, q.p, q.t, rev); e != nil {
				return e
			}
			q.who.User.ID = t.Creator
			return q.emit(rev, "engine_admitted", "intake", a.State, a.ID)
		})
		if e != nil || !found {
			return count, e
		}
		count++
	}
	return count, nil
}
