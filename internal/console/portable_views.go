package console

import (
	"fmt"

	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/design"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/portable"
)

func (q *request) portablePin(packet string, data []byte) string {
	return domain.Key("console.portable.archive.v1", q.w, q.p, portableTicket, 1, packet, domain.Hash(data))
}

func (q *request) archive() (portable.Archive, error) {
	var a portable.Archive
	var pin, packet, status, digest, manifest string
	var data []byte
	err := q.tx.QueryRow(`SELECT i.request,i.packet,i.status,i.observed,i.digest,d.digest
    FROM portable_imports i JOIN designs d USING(workspace,project,ticket,revision)
    JOIN admissions a USING(workspace,project,ticket,revision)
    WHERE i.workspace=? AND i.project=? AND i.ticket=? AND i.revision=1 AND a.status=i.status AND a.run_id IS NULL`, q.w, q.p, portableTicket).
		Scan(&pin, &packet, &status, &data, &digest, &manifest)
	if err != nil {
		return a, err
	}
	if !domain.Digest(packet) || q.portablePin(packet, data) != digest || domain.Strict(data, &a) != nil ||
		!a.Valid() || a.Manifest != manifest || a.Request != pin || a.StatusCode() != status {
		return portable.Archive{}, domain.ErrCorrupt
	}
	return a, nil
}

func (q *request) portableDesign(t Ticket, digest string) (design.Manifest, artifacts.Bundle, error) {
	var data []byte
	var b artifacts.Bundle
	if !observedTicket(q.t) || t.Scope.Ticket != q.t || t.Scope.Project != q.p || t.Scope.Workspace != q.w || t.Scope.Revision != 1 {
		return design.Manifest{}, nil, errScope
	}
	a, e := q.archive()
	if e != nil {
		return design.Manifest{}, nil, errScope
	}
	e = q.tx.QueryRow("SELECT bundle FROM designs WHERE workspace=? AND project=? AND ticket=? AND revision=1 AND digest=?", q.w, q.p, q.t, digest).Scan(&data)
	if e != nil || domain.Strict(data, &b) != nil {
		return design.Manifest{}, nil, domain.ErrCorrupt
	}
	m, e := q.verifyObservedDesign(a, b, digest)
	if e != nil {
		return design.Manifest{}, nil, e
	}
	return m, b, nil
}

func portableUsage(a observedRun) object {
	return object{"tokens": a.Tokens, "scope": "pilot_revision", "attempts": 2, "source": "portable_journal", "estimated_usd": nil, "settled_usd": nil, "settled_usd_micros": nil}
}

func portableTimes(a observedRun) object {
	return object{"spec": a.Spec.Completed.Sub(a.Spec.Started).Seconds(),
		"review_wait": a.Approved.Sub(a.Spec.Completed).Seconds(),
		"implement":   a.Development.Completed.Sub(a.Development.Started).Seconds()}
}
func portableLinks(a observedRun) object {
	v := object{"basis": a.Basis, "source": "operator_observation", "request_digest": a.Request,
		"subject_digest": a.Subject, "approval_digest": a.Decision, "approved_at": a.Approved.Unix(),
		"manifest_digest": a.Manifest, "candidate_digest": a.Candidate, "base_sha": a.Base, "model": a.Model,
		"ci": "unverified", "deployment": "out_of_scope"}
	if c := a.CI; c != nil {
		root := "https://github.com/" + portable.Repository
		run := fmt.Sprintf("%s/actions/runs/%d", root, c.Run)
		v["ci"] = "verified"
		v["candidate_sha"] = c.SHA
		v["commit_url"] = root + "/commit/" + c.SHA
		v["actions_url"] = fmt.Sprintf("%s/attempts/%d", run, c.Attempt)
		v["build_url"] = fmt.Sprintf("%s/job/%d", run, c.BuildJob)
		v["qa_url"] = fmt.Sprintf("%s/job/%d", run, c.QAJob)
		v["receipt_digest"] = c.Proof
		v["completed_at"] = c.Completed.Unix()
		if a.Ticket == catalogTicket {
			v["checks_kind"] = "catalog_pair"
			v["verified_jobs"] = 2
			v["inventory_digest"] = a.inventory
			v["dependency_receipt"] = a.dependency
			v["deployment"] = "release_pending"
			if a.stage != nil {
				v["deployment"] = stagedCatalog
				v["stage"] = a.stage.evidence()
			}
		} else {
			v["passed"] = 3
		}
	}
	return v
}

// A completed CI pair is one milestone. It supplies neither independent
// job durations nor proof that a deployment ran.
func portablePhase(a observedRun) (string, int) {
	if a.stage != nil {
		return "deploy", 3
	}
	if a.CI != nil {
		return "qa_review", 2
	}
	return "implement", 1
}

func (q *request) portableRow(row object, measure bool) error {
	a, e := q.observation()
	if e != nil {
		return e
	}
	phase, version := portablePhase(a)
	row["phase"], row["run_version"], row["execution"] = phase, version, "portable_observation"
	row["read_only"], row["worker_authorized"] = true, false
	if a.stage != nil {
		row["run_state"] = stagedCatalog
	}
	row["usage"], row["evidence"] = portableUsage(a), portableLinks(a)
	if measure {
		row["measurement"] = object{"scope": "pilot_revision", "revision": 1, "state_seconds": portableTimes(a), "delivery": deliveryWindow{}, "remaining_tokens": nil, "remaining_turns": nil, "remaining_cloud_usd_micros": nil}
	}
	return nil
}

func portableDAG(a observedRun) []object {
	check := "unverified"
	if a.CI != nil {
		check = "verified"
	}
	node := func(id, phase, kind, state string, needs ...string) object {
		v := object{"id": id, "phase": phase, "kind": kind, "state": state, "needs": append([]string{}, needs...), "attempts": 0}
		if kind == "agent" {
			v["attempts"], v["provider"], v["role"] = 1, "codex", id
		}
		return v
	}
	rows := []object{
		node("intake", "intake", "input", "pinned"),
		node("triage", "triage", "decision", "not_observed"),
		node("spec", "spec", "agent", "succeeded", "intake"),
		node("spec_gate", "spec", "wait", "approved", "spec"),
		node("implement", "implement", "agent", "succeeded", "spec_gate"),
		node("build", "build", "check", check, "implement"),
		node("qa_execute", "qa_review", "check", check, "implement"),
		node("deploy", "deploy", "delivery", "out_of_scope"),
	}
	if a.Ticket == catalogTicket {
		rows[0]["dependency_ticket"] = portableTicket
		rows[0]["dependency_digest"] = a.dependency
		state := "release_pending"
		if a.stage != nil {
			state = stagedCatalog
		}
		rows[len(rows)-1] = node("deploy", "deploy", "delivery", state, "build", "qa_execute")
	}
	return rows
}

func (q *request) portableInspect(t Ticket, p Plan) (any, error) {
	a, e := q.observation()
	if e != nil {
		return nil, e
	}
	summary, e := q.summary(t)
	if e != nil {
		return nil, e
	}
	blockers := []string{}
	if a.Ticket == catalogTicket && a.stage == nil {
		blockers = append(blockers, "release_review_required")
	}
	if a.CI == nil {
		blockers = append(blockers, "independent_ci_unverified")
	}
	phase, version := portablePhase(a)
	return object{"ticket": t, "plan": p, "phases": stages, "timeline": summary, "worker_authorized": false, "repository_verified": false,
		"execution": "portable_observation", "read_only": true, "role": q.role, "phase": phase, "eta": nil, "issue_url": nil,
		"usage": portableUsage(a), "state_seconds": portableTimes(a), "run_state": a.status, "run_version": version,
		"evidence": portableLinks(a), "review": q.reviewLinks(1, a.Manifest), "dag": portableDAG(a), "blockers": blockers,
		"activity": fmt.Sprintf("%s/workspaces/%s/projects/%s/tickets/%s/activity?revision=1", api, q.w, q.p, q.t)}, nil
}

func (q *request) portableActivity(t Ticket) (any, error) {
	a, e := q.observation()
	if e != nil {
		return nil, e
	}
	attempts := []object{}
	for _, turn := range []portable.Turn{a.Spec, *a.Development} {
		attempts = append(attempts, object{"node": turn.Role, "phase": turn.Role, "attempt": 1, "state": "succeeded", "provider": "codex", "model": a.Model,
			"started": turn.Started.Unix(), "completed": turn.Completed.Unix(), "wall_ms": turn.Completed.Sub(turn.Started).Milliseconds(),
			"input_digest": turn.Input, "output_digest": turn.Output, "turn_observed": true, "thread_digest": turn.Thread, "turn_digest": turn.Turn,
			"usage": object{"scope": "thread_cumulative", "source": "portable_journal", "tokens": turn.Tokens, "input": nil, "output": nil, "cached_input": nil, "reasoning_output": nil}})
	}
	events := []object{}
	add := func(node, action, state, digest string, when int64) {
		events = append(events, object{"sequence": len(events) + 1, "action": action, "state": state, "node": node, "phase": phaseFor(node), "occurred": when, "evidence": digest})
	}
	add("spec", "spec_observed", "succeeded", a.Manifest, a.Spec.Completed.Unix())
	add("spec_gate", "spec_approved", "approved", a.Decision, a.Approved.Unix())
	add("implement", "candidate_observed", "succeeded", a.Candidate, a.Development.Completed.Unix())
	if a.CI != nil {
		add("qa_execute", "actions_pair_verified", "verified", a.CI.Proof, a.CI.Completed.Unix())
	}
	observedAt := t.Updated
	if a.stage != nil {
		at := a.stage.Facts.Finished.Unix()
		add("deploy", "catalog_stage_observed", stagedCatalog, a.stage.Receipt.Proof, at)
		observedAt = max(observedAt, at)
	}
	_, version := portablePhase(a)
	return object{"scope": t.Scope, "revision_digest": t.Digest, "source": "portable_journal", "observed_at": observedAt, "version": version,
		"state": a.status, "run_id": a.Request, "execution": "portable_observation", "worker_authorized": false,
		"state_seconds": portableTimes(a), "usage": portableUsage(a), "evidence": portableLinks(a), "events": events, "attempts": attempts}, nil
}
