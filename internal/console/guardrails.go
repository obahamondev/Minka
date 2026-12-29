package console

import (
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"errors"
	"slices"
	"strconv"

	"github.com/obahamondev/Minka/internal/domain"
)

//go:embed policy_reviews.sql
var policySchema string

// The server evaluates a proposed project policy against the same workflow
// bounds as a real pin. This projection cannot contact a provider, reserve
// tokens, start a run or rewrite a ticket's historical policy.
type policyImpact struct {
	Before         Plan     `json:"before"`
	After          Plan     `json:"after"`
	Membership     int64    `json:"membership_version"`
	Fields         []string `json:"changed_fields"`
	Tickets        int64    `json:"affected_tickets"`
	TicketSample   []string `json:"ticket_sample"`
	Revisions      int64    `json:"revision_count"`
	Previews       int64    `json:"active_previews"`
	PreviewSet     string   `json:"preview_set"`
	Connections    int64    `json:"connection_count"`
	Pending        int64    `json:"pending_reviews"`
	Outstanding    int64    `json:"unsettled_operations"`
	RequiresReview bool     `json:"independent_review"`
	Blocked        bool     `json:"blocked"`
}

func changedConfig(before, after Config) []string {
	fields := []string{}
	if before.Tracker != after.Tracker {
		fields = append(fields, "tracker")
	}
	if before.Binding != after.Binding {
		fields = append(fields, "binding")
	}
	if before.Scope != after.Scope {
		fields = append(fields, "scope")
	}
	if before.Repository != after.Repository {
		fields = append(fields, "repository")
	}
	if before.Branch != after.Branch {
		fields = append(fields, "branch")
	}
	if before.Base != after.Base {
		fields = append(fields, "base_sha")
	}
	if before.Model != after.Model {
		fields = append(fields, "model")
	}
	if before.Target != after.Target {
		fields = append(fields, "target")
	}
	if before.Build != after.Build {
		fields = append(fields, "build")
	}
	if !slices.Equal(before.Files, after.Files) {
		fields = append(fields, "allowed_files")
	}
	if !slices.Equal(before.Checks, after.Checks) {
		fields = append(fields, "allowed_checks")
	}
	if before.MaxTurns != after.MaxTurns {
		fields = append(fields, "max_turns")
	}
	if before.MaxTokens != after.MaxTokens {
		fields = append(fields, "max_tokens")
	}
	if before.MaxSeconds != after.MaxSeconds {
		fields = append(fields, "max_seconds")
	}
	return fields
}

func (q *request) policyChange(expected int64, cfg Config) (policyImpact, error) {
	var x policyImpact
	if expected < 1 {
		return x, domain.ErrInvalid
	}
	p, e := q.plan(0)
	if e != nil {
		return x, e
	}
	if p.Version != expected {
		return x, domain.ErrStale
	}
	next, e := q.makePlan(p.Version+1, cfg)
	if e != nil {
		return x, e
	}
	x.Before, x.After = p, next
	x.Fields = changedConfig(p.Config, cfg)
	x.TicketSample = []string{}
	if e = q.tx.QueryRow("SELECT version FROM workspaces WHERE id=?", q.w).Scan(&x.Membership); e != nil {
		return x, e
	}
	// Count only tickets pinned to this version. Every current revision
	// increase changes the digest even when the ticket count stays steady.
	e = q.tx.QueryRow(`WITH affected AS (
 SELECT workspace,project,id AS ticket,revision FROM tickets WHERE workspace=?1 AND project=?2 AND version=?3)
 SELECT COUNT(*), COALESCE(SUM(revision),0),
 (SELECT COUNT(*) FROM connections WHERE workspace=?1 AND project=?2 AND version=?3),
 (SELECT COUNT(*) FROM inbox JOIN affected USING(workspace,project,ticket,revision) WHERE status='pending' AND expires>?4),
 (SELECT COUNT(*) FROM issue_deliveries JOIN affected USING(workspace,project,ticket) WHERE status NOT IN ('verified','read_import','read_revision')) +
 (SELECT COUNT(*) FROM admissions JOIN affected USING(workspace,project,ticket,revision) WHERE status='pending') +
 (SELECT COUNT(*) FROM tracker_polls WHERE workspace=?1 AND project=?2 AND version=?3 AND status='syncing' AND until_time>?4)
 FROM affected`, q.w, q.p, p.Version, q.now).Scan(&x.Tickets, &x.Revisions, &x.Connections, &x.Pending, &x.Outstanding)
	if e != nil {
		return x, e
	}
	drafts, e := q.tx.Query("SELECT author,digest,expires FROM previews WHERE workspace=? AND project=? AND version=? AND expires>? ORDER BY author", q.w, q.p, p.Version, q.now)
	if e != nil {
		return x, e
	}
	defer drafts.Close()
	x.PreviewSet = domain.Key("console.policy.drafts.v1", p.Digest)
	for drafts.Next() {
		var user, digest string
		var expires int64
		if e = drafts.Scan(&user, &digest, &expires); e != nil {
			return x, e
		}
		x.Previews++
		x.PreviewSet = domain.Key(x.PreviewSet, user, digest, expires)
	}
	if e = drafts.Err(); e != nil {
		return x, e
	}
	if e = drafts.Close(); e != nil {
		return x, e
	}
	rows, e := q.tx.Query("SELECT id FROM tickets WHERE workspace=? AND project=? AND version=? ORDER BY id LIMIT 8", q.w, q.p, p.Version)
	if e != nil {
		return x, e
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			return x, e
		}
		x.TicketSample = append(x.TicketSample, id)
	}
	// Only tightening numeric limits on an unused policy is low impact.
	// Moving a binding, invalidating previews or freezing a ticket is sensitive.
	reduced := p.Config
	reduced.MaxTurns, reduced.MaxTokens, reduced.MaxSeconds = cfg.MaxTurns, cfg.MaxTokens, cfg.MaxSeconds
	x.RequiresReview = x.Tickets > 0 || x.Previews > 0 || x.Connections > 0 || cfg.MaxTurns > p.Config.MaxTurns || cfg.MaxTokens > p.Config.MaxTokens ||
		cfg.MaxSeconds > p.Config.MaxSeconds || domain.Key(reduced) != domain.Key(cfg)
	x.Blocked = len(x.Fields) == 0 || x.Pending != 0 || x.Outstanding != 0
	return x, rows.Err()
}

func (q *request) policyPin(x policyImpact, key string, created int64) string {
	return domain.Key("console.project.preview.v1", q.w, q.p, q.who.User.ID, x, key, created)
}

func previewPolicy(q *request) (any, error) {
	var v configInput
	if q.decode(&v) != nil || v.Expected == nil || v.Accepted || v.Preview != "" || v.Reason != "" {
		return nil, domain.ErrInvalid
	}
	x, e := q.policyChange(*v.Expected, v.Config)
	if e != nil {
		return nil, e
	}
	pin := q.policyPin(x, q.r.Header.Get("Idempotency-Key"), q.now)
	return object{"impact": x, "preview_digest": pin, "expires": q.now + previewLifetime, "worker_authorized": false,
		"execution_authorized": false, "provider_requests": 0, "model_turns": 0, "applied": false}, nil
}

type policyProposal struct {
	Impact policyImpact `json:"impact"`
	Reason string       `json:"justification"`
}
type policyRequest struct {
	ID        string         `json:"id"`
	Author    string         `json:"author"`
	Preview   string         `json:"preview_digest"`
	Subject   string         `json:"subject"`
	Proposal  policyProposal `json:"proposal"`
	Created   int64          `json:"created"`
	Expires   int64          `json:"expires"`
	Status    string         `json:"status"`
	Responder string         `json:"responder,omitempty"`
	Reason    string         `json:"reason,omitempty"`
	Decided   int64          `json:"decided,omitempty"`
}

func (x policyRequest) subject(w, p string) string {
	return domain.Key("console.project.review.v1", w, p, x.ID, x.Author, x.Preview, x.Proposal, x.Created, x.Expires)
}
func (q *request) confirmPolicy(v configInput) (any, error) {
	if !v.Accepted || !domain.Digest(v.Preview) || !clean(v.Reason, 512, true) {
		return nil, domain.ErrDenied
	}
	x, e := q.policyChange(*v.Expected, v.Config)
	if e != nil {
		return nil, e
	}
	key, created, e := q.previewKey(q.who.User.ID, v.Preview)
	if e != nil {
		return nil, e
	}
	if v.Preview != q.policyPin(x, key, created) {
		return nil, domain.ErrStale
	}
	if x.Blocked {
		return nil, domain.ErrWait
	}
	r := policyRequest{ID: rand.Text(), Author: q.who.User.ID, Preview: v.Preview, Proposal: policyProposal{x, v.Reason},
		Created: q.now, Expires: q.now + previewLifetime, Status: "pending"}
	r.Subject = r.subject(q.w, q.p)
	raw, e := json.Marshal(r.Proposal)
	if e != nil || len(raw) > 128<<10 || domain.Sensitive(raw) {
		return nil, domain.ErrInvalid
	}
	res, e := q.tx.Exec(`INSERT INTO policy_reviews VALUES(?,?,?,?,?,?,?,?,?,?)
 ON CONFLICT(workspace,project,preview) DO NOTHING`, q.w, q.p, x.Before.Version, r.ID, r.Author, r.Preview, r.Subject, raw, r.Created, r.Expires)
	if e != nil {
		return nil, e
	}
	if n, e := res.RowsAffected(); e != nil || n != 1 {
		return nil, domain.ErrConflict
	}
	if e = q.emit(0, "policy_review_requested", "intake", "pending", r.Subject); e != nil {
		return nil, e
	}
	if !x.RequiresReview {
		return q.finishPolicy(r, "approve", v.Reason)
	}
	return object{"request": r, "next": "review_inbox", "applied": false, "worker_authorized": false, "execution_authorized": false}, nil
}

const policyRows = `SELECT r.id,r.author,r.preview,r.subject,r.proposal,r.created,r.expires,
 COALESCE(d.choice,''),COALESCE(d.responder,''),COALESCE(d.reason,''),COALESCE(d.decided,0),r.version,
 COALESCE(d.subject,'') FROM policy_reviews r LEFT JOIN policy_decisions d USING(workspace,project,id)
 WHERE r.workspace=? AND r.project=?`

func (q *request) readPolicyRequest(row interface{ Scan(...any) error }) (policyRequest, error) {
	var r policyRequest
	var proposal []byte
	var choice, subject string
	var version int64
	e := row.Scan(&r.ID, &r.Author, &r.Preview, &r.Subject, &proposal, &r.Created, &r.Expires, &choice, &r.Responder, &r.Reason, &r.Decided, &version, &subject)
	if e != nil {
		return r, e
	}
	if domain.Strict(proposal, &r.Proposal) != nil || !domain.Digest(r.Preview) || r.Subject != r.subject(q.w, q.p) ||
		version != r.Proposal.Impact.Before.Version || r.Expires != r.Created+previewLifetime ||
		(choice != "" && (subject != r.Subject || r.Decided < r.Created || r.Decided >= r.Expires)) {
		return r, domain.ErrCorrupt
	}
	switch choice {
	case "approve":
		r.Status = "approved"
	case "reject":
		r.Status = "rejected"
	case "withdraw":
		r.Status = "withdrawn"
	case "":
		r.Status = "pending"
		if q.now >= r.Expires {
			r.Status = "expired"
		}
	default:
		return r, domain.ErrCorrupt
	}
	return r, nil
}

// Recompute the entire impact, including the membership generation, before
// an independent decision. A changed scope cannot reuse an existing review.
func (q *request) refreshPolicy(r *policyRequest) error {
	if r.Status != "pending" {
		return nil
	}
	impact := r.Proposal.Impact
	current, e := q.policyChange(impact.Before.Version, impact.After.Config)
	if errors.Is(e, domain.ErrStale) || e == nil && (current.Blocked || domain.Key(current) != domain.Key(impact)) {
		r.Status = "stale"
		return nil
	}
	return e
}

func decidePolicy(q *request) (any, error) {
	var v struct {
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
		Subject  string `json:"subject"`
		Version  int64  `json:"expected_version"`
		Accepted bool   `json:"accepted"`
	}
	id := q.r.PathValue("id")
	if !slug.MatchString(id) || q.decode(&v) != nil || !v.Accepted || !clean(v.Reason, 512, true) ||
		!domain.Digest(v.Subject) || !slices.Contains([]string{"approve", "reject", "withdraw"}, v.Decision) {
		return nil, domain.ErrInvalid
	}
	r, e := q.readPolicyRequest(q.tx.QueryRow(policyRows+" AND r.id=?", q.w, q.p, id))
	if e != nil {
		return nil, e
	}
	if (v.Decision == "withdraw") != (q.who.User.ID == r.Author) {
		return nil, domain.ErrDenied
	}
	if r.Subject != v.Subject || r.Proposal.Impact.Before.Version != v.Version || r.Created > q.now {
		return nil, domain.ErrStale
	}
	if e = q.refreshPolicy(&r); e != nil {
		return nil, e
	}
	if r.Status != "pending" {
		return nil, domain.ErrStale
	}
	return q.finishPolicy(r, v.Decision, v.Reason)
}

func (q *request) finishPolicy(r policyRequest, choice, reason string) (any, error) {
	if r.Proposal.Impact.RequiresReview && choice == "approve" && r.Author == q.who.User.ID {
		return nil, domain.ErrDenied
	}
	if _, e := q.tx.Exec("INSERT INTO policy_decisions VALUES(?,?,?,?,?,?,?,?)", q.w, q.p, r.ID, q.who.User.ID, r.Subject, choice, reason, q.now); e != nil {
		return nil, e
	}
	if e := q.emit(0, "policy_review_decided", "intake", choice, r.Subject); e != nil {
		return nil, e
	}
	out := object{}
	if choice == "approve" {
		var e error
		out, e = q.pinPlan(r.Proposal.Impact.After, r.Author)
		if e != nil {
			return nil, e
		}
	}
	out["decision"], out["subject"], out["applied"] = choice, r.Subject, choice == "approve"
	out["worker_authorized"], out["execution_authorized"] = false, false
	return out, nil
}

type policyHistory struct {
	Plan    Plan   `json:"plan"`
	Author  string `json:"author"`
	Created int64  `json:"created"`
	Tickets int64  `json:"tickets"`
}

func guardrails(q *request) (any, error) {
	before := int64(0)
	if values := q.r.URL.Query(); len(values) > 0 {
		var e error
		before, e = strconv.ParseInt(values.Get("before"), 10, 64)
		if e != nil || before <= 0 || len(values) != 1 || len(values["before"]) != 1 {
			return nil, domain.ErrInvalid
		}
	}
	// Read a bounded page. Do not rely on unverified historical config JSON.
	rows, e := q.tx.Query(`SELECT l.version,l.author,l.created,
 (SELECT COUNT(*) FROM tickets t WHERE t.workspace=l.workspace AND t.project=l.project AND t.version=l.version)
 FROM plans l WHERE l.workspace=? AND l.project=? AND (?=0 OR l.version<?)
 ORDER BY l.version DESC LIMIT 11`, q.w, q.p, before, before)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	history := []policyHistory{}
	var next int64
	for rows.Next() {
		if len(history) == 10 {
			next = history[9].Plan.Version
			break
		}
		var h policyHistory
		if e = rows.Scan(&h.Plan.Version, &h.Author, &h.Created, &h.Tickets); e != nil {
			return nil, e
		}
		history = append(history, h)
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	if e = rows.Close(); e != nil {
		return nil, e
	}
	for i, h := range history {
		history[i].Plan, e = q.plan(h.Plan.Version)
		if e != nil {
			return nil, e
		}
	}
	reviews := []policyRequest{}
	if before == 0 {
		list, e := q.tx.Query(policyRows+` ORDER BY CASE WHEN d.choice IS NULL AND r.expires>? THEN 0 ELSE 1 END,r.rowid DESC LIMIT 25`, q.w, q.p, q.now)
		if e != nil {
			return nil, e
		}
		defer list.Close()
		for list.Next() {
			r, e := q.readPolicyRequest(list)
			if e != nil {
				return nil, e
			}
			reviews = append(reviews, r)
		}
		if e = list.Err(); e != nil {
			return nil, e
		}
		if e = list.Close(); e != nil {
			return nil, e
		}
		for i := range reviews {
			if e = q.refreshPolicy(&reviews[i]); e != nil {
				return nil, e
			}
		}
	}
	budget := q.c.graph.Defaults.Budget
	return object{"history": history, "next_before": next, "reviews": reviews,
		"limits": object{"max_tokens": budget.Tokens, "max_seconds": budget.Seconds, "max_turns": budget.Turns, "max_cloud_usd": 0,
			"approval": "manual", "worker_authorized": false, "deployment_authorized": false}}, nil
}
