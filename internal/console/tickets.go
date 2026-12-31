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
	"github.com/obahamondev/Minka/internal/tracker"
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

func (d Draft) content() string {
	return d.Context + "\nRequirements\n- " + strings.Join(d.Requirements, "\n- ") + "\nAcceptance\n- " + strings.Join(d.Criteria, "\n- ")
}

type Ticket struct {
	ImportReference string                `json:"import_reference,omitempty"`
	Import          *sourceObservation    `json:"import,omitempty"`
	Issue           *tracker.IssueReceipt `json:"issue,omitempty"`
	Scope           guidance.Scope        `json:"scope"`
	Creator         string                `json:"creator"`
	PolicyVersion   int64                 `json:"policy_version"`
	Created         int64                 `json:"created"`
	Digest          string                `json:"revision_digest"`
	Draft           Draft                 `json:"draft"`
	State           string                `json:"admission"`
	Run             string                `json:"run_id,omitempty"`
	Updated         int64                 `json:"updated"`
}

func (q *request) previewID(p Plan, d Draft) string {
	if p.Config.Tracker != "local" {
		g, ok := q.grantFor(p)
		if !ok {
			return ""
		}
		return domain.Key("console.issue.v1", p.Digest, g.pin(), q.issueDraft(g, d))
	}
	return domain.Key("console.ticket.v1", q.w, q.p, q.who.User.ID, p.Digest, d)
}
func preview(q *request) (any, error) {
	var v struct {
		Version int64 `json:"expected_version"`
		Publish bool  `json:"publish_issue"`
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
	g, _, e := q.target(p, v.Publish)
	if e != nil {
		return nil, e
	}
	issue, e := q.issuePreview(g, v.Draft, v.Publish)
	if e != nil {
		return nil, e
	}
	digest := q.previewID(p, v.Draft)
	expires := q.now + 900
	data, _ := json.Marshal(v.Draft)
	_, e = q.tx.Exec(`INSERT INTO previews VALUES(?,?,?,?,?,?,?) ON CONFLICT(workspace,project,author) DO UPDATE SET
 version=excluded.version,digest=excluded.digest,draft=excluded.draft,expires=excluded.expires`, q.w, q.p, q.who.User.ID, p.Version, digest, data, expires)
	return object{"digest": digest, "expires": expires, "draft": v.Draft, "version": p.Version, "tracker": p.Config.Tracker, "issue": issue, "publish_issue": v.Publish, "workflow_digest": p.Workflow, "policy_digest": p.Digest, "will_execute": false, "max_tokens": p.Config.MaxTokens, "max_cloud_usd": 0, "next": "confirm_ticket"}, e
}
func confirm(q *request) (any, error) {
	var v struct {
		Digest  string `json:"digest"`
		Publish bool   `json:"publish_issue"`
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
	g, pin, e := q.target(p, v.Publish)
	if e != nil {
		return nil, e
	}
	if domain.Strict(raw, &draft) != nil || !draft.valid() {
		return nil, domain.ErrCorrupt
	}
	if q.previewID(p, draft) != v.Digest {
		return nil, domain.ErrStale
	}
	q.t = rand.Text()
	if _, e = q.tx.Exec("INSERT INTO tickets VALUES(?,?,?,?,?,?,1,?)", q.w, q.p, q.t, uid, p.Version, v.Digest, q.now); e != nil {
		return nil, e
	}
	if v.Publish {
		return reply(q.t), q.prepareIssue(p, draft, v.Digest, g, pin)
	}
	return reply(q.t), q.addRevision(p, 1, draft, v.Digest)
}
func (q *request) addRevision(p Plan, rev int64, d Draft, approval string) error {
	if !d.valid() || !domain.Digest(approval) || p.Config.Tracker != "local" {
		return domain.ErrDenied
	}
	return q.revision(p, rev, d, approval, "pending")
}
func (q *request) revision(p Plan, rev int64, d Draft, approval, state string) error {
	raw, _ := json.Marshal(d)
	digest := domain.Key("local.revision.v1", q.w, q.p, q.t, rev, p.Digest, d, approval)
	if _, e := q.tx.Exec("INSERT INTO revisions VALUES(?,?,?,?,(SELECT creator FROM tickets WHERE workspace=? AND project=? AND id=?),?,?,?,?)", q.w, q.p, q.t, rev, q.w, q.p, q.t, raw, digest, q.now, approval); e != nil {
		return e
	}
	if _, e := q.tx.Exec("INSERT INTO admissions(workspace,project,ticket,revision,status,updated) VALUES(?,?,?,?,?,?)", q.w, q.p, q.t, rev, state, q.now); e != nil {
		return e
	}
	return q.emit(rev, "revision_recorded", "intake", state, digest)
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
	if domain.Strict(raw, &t.Draft) != nil {
		return t, Plan{}, domain.ErrCorrupt
	}
	return q.verifyTicket(t, approval, nil)
}

// Snapshot pages retain the joined revision and reuse a verified plan only
// inside the same authorized project transaction. Individual views use the
// same binding and draft checks.
func (q *request) verifyTicket(t Ticket, approval string, plans map[int64]Plan) (Ticket, Plan, error) {
	var e error
	p, known := plans[t.PolicyVersion]
	if !known {
		p, e = q.plan(t.PolicyVersion)
		if e != nil {
			return t, p, e
		}
		if plans != nil {
			plans[t.PolicyVersion] = p
		}
	}
	t.Scope.Workspace = q.w
	t.Scope.Project = q.p
	t.Scope.Ticket = q.t
	if !t.Draft.valid() || t.Digest != domain.Key("local.revision.v1", q.w, q.p, q.t, t.Scope.Revision, p.Digest, t.Draft, approval) {
		return t, p, domain.ErrCorrupt
	}
	t.Issue, e = q.issue(&t, p)
	return t, p, e
}

func (t Ticket) item(p Plan) domain.Item {
	i := domain.Item{
		Ref:     domain.Ref{Binding: fmt.Sprintf("local:%s:v%d", t.Scope.Project, p.Version), Native: t.Scope.Ticket},
		Project: t.Scope.Project, External: t.Scope.Ticket, Revision: fmt.Sprintf("r%d", t.Scope.Revision),
		Updated: time.Unix(t.Created, t.Scope.Revision).UTC(), Title: t.Draft.Title,
		Body:  t.Draft.content(),
		State: "ready", DependenciesKnown: true, Dispatchable: true,
	}
	if t.Issue != nil {
		// This is the approved local intake snapshot with a linked issue,
		// never a claim of tracker readiness or current dependency state.
		i.URL = t.Issue.URL
		i.SourceState = "confirmed_snapshot"
		i.DependenciesKnown = t.Issue.DependenciesClear
		i.Dispatchable = i.DependenciesKnown
		if t.Import != nil {
			i.SourceState = "read_import"
			i.State = t.Import.State
			i.Dispatchable = i.State == "ready" && i.DependenciesKnown
		}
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

// RecoverAdmissions drains the finite backlog visible at startup before
// accepting requests. New provider actions, unconfirmed deliveries and
// portable observations are outside the admission queue.
func (c *Server) RecoverAdmissions(ctx context.Context) (int, error) {
	var backlog int
	if err := c.s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM admissions WHERE status='pending'").Scan(&backlog); err != nil {
		return 0, err
	}
	done := 0
	for done < backlog {
		limit := min(128, backlog-done)
		n, err := c.Reconcile(ctx, limit)
		done += n
		if err != nil || n < limit {
			return done, err
		}
	}
	return done, nil
}

// Only after a successful control transaction, deliver the durable local
// intent even if the browser disconnects. Never detach an external action.
// No dispatch, credential, model, tracker or deployment API is called here.
func (c *Server) finishAdmissions(workspace, project string) (int, error) {
	if workspace == "" || project == "" {
		return 0, domain.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	const batch = 16
	n, err := c.reconcile(ctx, batch, workspace, project)
	if n > 0 {
		c.wakeProject(workspace, project)
	}
	if err != nil || n < batch {
		return n, err
	}
	var pending bool
	if err = c.s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM admissions WHERE workspace=? AND project=? AND status='pending')", workspace, project).Scan(&pending); err != nil {
		return n, err
	}
	if pending {
		return n, domain.ErrWait
	}
	return n, nil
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
			if e != nil || g.Hash() != p.Workflow || p.Config.Tracker != "local" && (!issueProvider(p.Config.Tracker) || t.Issue == nil) {
				return domain.ErrDenied
			}
			db, e := c.s.ledger(ctx, q.p)
			if e != nil {
				return e
			}
			defer db.Close()
			item := t.item(p)
			profile := q.profile(p)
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
