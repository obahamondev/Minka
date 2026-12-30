package console

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/guidance"
	"github.com/obahamondev/Minka/internal/store"
)

var stages = []string{"intake", "triage", "spec", "implement", "qa_review", "build", "deploy"}

func phaseFor(id string) string {
	switch id {
	case "intake", "triage", "implement", "deploy":
		return id
	case "investigate", "split_gate", "split", "children":
		return "triage"
	case "spec", "spec_gate":
		return "spec"
	case "qa_plan", "qa_execute", "review", "ci", "ci_merge_gate", "merge":
		return "qa_review"
	case "post_merge_ci", "build", "local_build":
		return "build"
	case "staging", "verify_staging", "promotion_gate", "production", "verify_production", "rollback", "verify_rollback":
		return "deploy"
	default:
		return ""
	}
}
func (q *request) nodes(run *store.Run) []object {
	out := []object{}
	graph := q.c.graph
	if run != nil {
		graph = run.Workflow
	}
	for _, n := range graph.Nodes {
		state := "not_started"
		var rec store.Record
		if run != nil {
			rec = run.Records[n.ID]
			if rec.State != "" {
				state = rec.State
			}
		}
		if !n.Active() || n.ID == "promotion_gate" && graph.Mode != "production" {
			state = "disabled"
		}
		row := object{"id": n.ID, "kind": n.Kind, "phase": phaseFor(n.ID), "needs": n.Needs, "state": state, "attempts": rec.Tries}
		if n.Kind == "agent" {
			row["provider"] = n.Provider
			row["role"] = n.ID
		}
		if rec.Output != "" {
			row["output_digest"] = rec.Output
		}
		out = append(out, row)
	}
	return out
}

func snapshot(q *request) (any, error) { return q.readSnapshot(false) }

func (q *request) readSnapshot(measure bool) (any, error) {
	var seq, version int64
	var name string
	if e := q.tx.QueryRow("SELECT name,version,sequence FROM projects WHERE workspace=? AND id=?", q.w, q.p).Scan(&name, &version, &seq); e != nil {
		return nil, e
	}
	params := q.r.URL.Query()
	after := params.Get("after")
	if ((measure || after != "") && params.Get("at") != q.cursor(seq)) || (after != "" && !slug.MatchString(after)) {
		return nil, errCursor
	}
	rows, e := q.tx.Query(`SELECT t.id,t.creator,t.version,r.revision,r.draft,a.status,a.run_id,a.updated,t.created,r.subject,r.approval
 FROM tickets t JOIN revisions r ON r.workspace=t.workspace AND r.project=t.project AND r.ticket=t.id AND r.revision=t.revision
 JOIN admissions a ON a.workspace=t.workspace AND a.project=t.project AND a.ticket=t.id AND a.revision=t.revision
 WHERE t.workspace=? AND t.project=? AND t.id>? ORDER BY t.id LIMIT 101`, q.w, q.p, after)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := object{"workspace": q.w, "project": q.p, "name": name, "version": version, "sequence": seq, "cursor": q.cursor(seq), "role": q.role, "phases": stages, "workflow": q.nodes(nil), "worker_authorized": false}
	if measure {
		out["observed_at"] = q.now
		out["format"] = "minka.project.metrics.v1"
	}
	list := []object{}
	var staged []stageRow
	for rows.Next() {
		if len(list) == 100 {
			out["next_after"] = list[99]["ticket"]
			break
		}
		var id, uid, state, subject, approval string
		var rev, pv, updated, created int64
		var run sql.NullString
		var raw []byte
		var d Draft
		if e = rows.Scan(&id, &uid, &pv, &rev, &raw, &state, &run, &updated, &created, &subject, &approval); e != nil {
			return nil, e
		}
		if domain.Strict(raw, &d) != nil {
			return nil, domain.ErrCorrupt
		}
		row := object{"ticket": id, "creator": uid, "policy_version": pv, "revision": rev, "title": d.Title, "phase": "intake", "admission": state, "updated": updated, "worker_authorized": false}
		if pv != version {
			row["read_only"], row["policy_superseded"] = true, true
		}
		if run.Valid {
			row["run_id"] = run.String
		}
		if measure {
			row["measurement"] = nil
		}
		if observedTicket(id) {
			reader := *q
			reader.t = id
			if e := reader.portableRow(row, measure); e != nil {
				return nil, e
			}
		} else if run.Valid && run.String != "" {
			t := Ticket{Creator: uid, PolicyVersion: pv, Created: created, Digest: subject, Draft: d, State: state, Run: run.String, Updated: updated}
			t.Scope = guidance.Scope{Workspace: q.w, Project: q.p, Ticket: id, Revision: rev}
			staged = append(staged, stageRow{ticket: t, approval: approval, row: row})
		}
		list = append(list, row)
	}
	if e = rows.Close(); e != nil {
		return nil, e
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	if e = q.projectStages(staged, measure); e != nil {
		return nil, e
	}
	out["tickets"] = list
	return out, nil
}

func (q *request) summary(t Ticket) (guidance.Summary, error) {
	rows, e := q.tx.Query(`SELECT sequence,kind,phase,state,subject FROM events WHERE workspace=? AND project=? AND ticket=? AND revision=? ORDER BY sequence DESC LIMIT ?`, q.w, q.p, q.t, t.Scope.Revision, guidance.MaxEvents)
	if e != nil {
		return guidance.Summary{}, e
	}
	defer rows.Close()
	var events []guidance.Event
	for rows.Next() {
		v := guidance.Event{Origin: &t.Scope}
		if e = rows.Scan(&v.Seq, &v.Kind, &v.Phase, &v.State, &v.Evidence); e != nil {
			return guidance.Summary{}, e
		}
		if v.Kind == "engine_admitted" {
			v.Blocker = "worker_not_authorized"
			v.Next = "configure_supervisor"
		}
		events = append(events, v)
	}
	if e = rows.Err(); e != nil {
		return guidance.Summary{}, e
	}
	return guidance.Summarize(t.Scope, events)
}

func revisionParam(r *http.Request) (int64, error) {
	vals := r.URL.Query()
	if !vals.Has("revision") {
		return 0, nil
	}
	rev, e := strconv.ParseInt(vals.Get("revision"), 10, 64)
	if len(vals["revision"]) != 1 || e != nil || rev < 1 {
		return 0, domain.ErrInvalid
	}
	return rev, nil
}
func inspect(q *request) (any, error) {
	rev, e := revisionParam(q.r)
	if e != nil {
		return nil, e
	}
	t, p, e := q.current(rev)
	if e != nil {
		return nil, e
	}
	if observedTicket(q.t) {
		return q.portableInspect(t, p)
	}
	summary, e := q.summary(t)
	if e != nil {
		return nil, e
	}
	blockers := []string{"worker_not_authorized"}
	var current int64
	if e = q.tx.QueryRow("SELECT version FROM projects WHERE workspace=? AND id=?", q.w, q.p).Scan(&current); e != nil {
		return nil, e
	}
	superseded := p.Version != current
	if superseded {
		blockers = append(blockers, "policy_superseded")
	}
	repoVerified := false
	if !superseded && p.Config.Tracker == "github" && ranks[q.role] >= ranks["editor"] {
		link, e := q.connection(p)
		if e != nil {
			return nil, e
		}
		repoVerified = link.Receipt != nil
	}
	if !repoVerified {
		blockers = append(blockers, "repository_unverified")
	}
	out := object{"ticket": t, "plan": p, "read_only": superseded, "policy_superseded": superseded, "phases": stages, "timeline": summary, "worker_authorized": false, "role": q.role, "phase": "intake",
		"repository_verified": repoVerified, "usage": object{"tokens": nil, "estimated_usd": nil, "settled_usd": nil, "source": "unknown"}, "eta": nil, "blockers": blockers, "issue_url": nil, "execution": "intake_only"}
	if t.Issue != nil {
		out["issue_url"] = t.Issue.URL
		out["tracker_sync"] = "creation_verified"
		if t.Import != nil {
			out["tracker_sync"] = "read_import"
			if t.Import.Change != "" {
				out["tracker_sync"] = "read_revision"
			}
			if t.Import.State != "ready" {
				blockers = append(blockers, "source_readiness_unverified")
				out["blockers"] = blockers
			}
		}
		if t.Creator == q.who.User.ID && ranks[q.role] >= ranks["editor"] {
			_, _, source, err := q.trackerReview(t, p)
			if err != nil {
				return nil, err
			}
			if source != nil {
				out["tracker_change"] = source
			} else if pending, err := q.needsSourceReview(t, p); err != nil {
				return nil, err
			} else if pending {
				// A revoked or stale grant cannot erase the change barrier. The
				// operator gets a reason to reconnect, never the cached changes.
				head, err := q.reviewCurrent(t, p)
				if err != nil {
					return nil, err
				}
				if head {
					blockers = append(blockers, "tracker_refresh_required")
					out["blockers"] = blockers
				}
			}
		}
		if !t.Issue.DependenciesClear {
			blockers = append(blockers, "tracker_dependencies_unresolved")
			out["blockers"] = blockers
		}
	} else if p.Config.Tracker != "local" {
		out["tracker_sync"] = t.State
		if t.State == "issue_requested" {
			out["next"] = "review_publication"
		} else {
			out["next"] = "inspect_delivery"
		}
	}
	var run *store.Run
	if t.Run != "" {
		obs, e := q.observe(t, p)
		if e != nil {
			return nil, e
		}
		run = obs.Run
		out["phase"] = runStage(run)
		out["usage"] = usageView(obs.Budget)
		out["state_seconds"] = intervals(obs.Events, q.now)
		out["activity"] = fmt.Sprintf("%s/workspaces/%s/projects/%s/tickets/%s/activity?revision=%d", api, q.w, q.p, q.t, t.Scope.Revision)
		out["run_state"] = run.State
		out["run_version"] = run.Version
	} else {
		out["blockers"] = append(blockers, "admission_pending")
	}
	out["dag"] = q.nodes(run)
	var mid string
	e = q.tx.QueryRow("SELECT digest FROM designs WHERE workspace=? AND project=? AND ticket=? AND revision=?", q.w, q.p, q.t, t.Scope.Revision).Scan(&mid)
	if e == nil {
		out["review"] = q.reviewLinks(t.Scope.Revision, mid)
	} else if !errors.Is(e, sql.ErrNoRows) {
		return nil, e
	}
	return out, nil
}
func revisions(q *request) (any, error) {
	rows, e := q.tx.Query(`SELECT r.revision,r.author,r.created,r.subject,r.approval,a.status,a.run_id,d.digest
 FROM revisions r JOIN admissions a ON a.workspace=r.workspace AND a.project=r.project AND a.ticket=r.ticket AND a.revision=r.revision
 LEFT JOIN designs d ON d.workspace=r.workspace AND d.project=r.project AND d.ticket=r.ticket AND d.revision=r.revision
 WHERE r.workspace=? AND r.project=? AND r.ticket=? ORDER BY r.revision DESC LIMIT 100`, q.w, q.p, q.t)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []object{}
	for rows.Next() {
		var rev, created int64
		var author, digest, approval, status string
		var run, mid sql.NullString
		if e = rows.Scan(&rev, &author, &created, &digest, &approval, &status, &run, &mid); e != nil {
			return nil, e
		}
		row := object{"revision": rev, "author": author, "created": created, "digest": digest, "basis": approval, "admission": status}
		if run.Valid {
			row["run_id"] = run.String
		}
		if mid.Valid {
			row["review"] = q.reviewLinks(rev, mid.String)
		}
		out = append(out, row)
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	if len(out) == 0 {
		return nil, errScope
	}
	return object{"revisions": out}, nil
}
func (q *request) reviewLinks(rev int64, digest string) object {
	base := fmt.Sprintf("%s/workspaces/%s/projects/%s/tickets/%s/designs/%d/%s/", api, q.w, q.p, q.t, rev, digest)
	return reviewURLs(base, digest)
}
func reviewURLs(base, digest string) object {
	return object{"manifest": digest, "reader": base + "review.html", "reader_es": base + "review.es.html", "manifest_url": base + "review-manifest.json", "verified_deployment": false}
}
