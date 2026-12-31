package console

import (
	"path/filepath"
	"slices"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/store"
)

// A requested target is not a run state. Even an accepted proposal may
// only create a new reviewed revision. The engine alone completes nodes.
type stageRequest struct {
	RepeatCurrent bool   `json:"repeat_current,omitempty"`
	From          string `json:"from"`
	To            string `json:"to"`
	RunVersion    int64  `json:"run_version"`
	Policy        string `json:"policy_digest"`
}
type stageImpact struct {
	Input         stageRequest `json:"request"`
	Direction     string       `json:"direction"`
	Entry         string       `json:"entry_node"`
	Prerequisites []string     `json:"prerequisites"`
	Outstanding   []string     `json:"outstanding"`
	HardGates     []string     `json:"hard_gates"`
	Blockers      []string     `json:"blockers"`
	Effect        string       `json:"effect"`
}

// Resolve from the pinned ledger, never from a requested board position.
func runStage(r *store.Run) string { return phaseFor(r.Stage().Node) }

type stageRow struct {
	ticket   Ticket
	approval string
	row      object
}

// Only immutable display fields are reusable. The current user's rights,
// ticket, policy and ledger contents are checked again on every page.
func (q *request) projectStages(rows []stageRow, measure bool) error {
	if len(rows) == 0 {
		return nil
	}
	if !slug.MatchString(q.p) || !private(filepath.Join(q.c.s.root, "runs-"+q.p, "state.sqlite"), false) {
		return errMethod
	}
	ctx := q.r.Context()
	db, err := q.c.s.ledger(ctx, q.p)
	if err != nil {
		return errMethod
	}
	defer db.Close()
	plans := make(map[int64]Plan)
	inputs := make([]store.StageBinding, 0, len(rows))
	stages := make(map[string]store.Stage, len(rows))
	for _, v := range rows {
		sub := *q
		sub.t = v.ticket.Scope.Ticket
		t, p, err := sub.verifyTicket(v.ticket, v.approval, plans)
		if err != nil {
			return err
		}
		item, profile := t.item(p), sub.profile(p)
		if measure {
			// Full usage and accounting still require an uncached,
			// transactionally consistent ledger observation.
			obs, err := db.Observe(ctx, t.Run, item, profile, p.Workflow)
			if err != nil {
				return err
			}
			stages[t.Run] = obs.Run.Stage()
			v.row["usage"] = usageView(obs.Budget)
			v.row["measurement"] = measureRun(t, p, obs, q.now)
		} else {
			inputs = append(inputs, store.StageBinding{ID: t.Run, Item: item, Profile: profile, Workflow: p.Workflow})
		}
	}
	if !measure {
		stages, err = db.ProjectStages(ctx, inputs, &q.c.stageCache)
		if err != nil {
			return err
		}
	}
	for _, v := range rows {
		row, t := v.row, v.ticket
		p := plans[t.PolicyVersion]
		stage, ok := stages[t.Run]
		if !ok || stage.Version < 1 {
			return domain.ErrCorrupt
		}
		row["phase"], row["run_version"], row["run_state"], row["policy_digest"] = phaseFor(stage.Node), stage.Version, stage.State, p.Digest
		row["can_preview_transition"] = row["read_only"] != true && t.Creator == q.who.User.ID && ranks[q.role] >= ranks["editor"] && p.Config.Tracker == "local" && !stage.Routed
	}
	return nil
}

// Check only the dependencies of the requested entry node. A skipped,
// missing or stale mandatory input cannot be waived by the creator or an admin.
func stagePlan(r *store.Run, in stageRequest) (stageImpact, error) {
	var out stageImpact
	from, to := slices.Index(stages, in.From), slices.Index(stages, in.To)
	if from < 0 || to < 0 || (from == to) != in.RepeatCurrent || in.RunVersion < 1 || !domain.Digest(in.Policy) {
		return out, domain.ErrInvalid
	}
	if r == nil || r.Version != in.RunVersion || r.Profile.Policy != in.Policy || runStage(r) != in.From {
		return out, domain.ErrStale
	}
	if r.Route != "" {
		return out, domain.ErrDenied
	}
	nodes := r.Nodes()
	out = stageImpact{Input: in, Direction: "advance", Effect: "review_revision_only", Prerequisites: []string{}, Outstanding: []string{}, HardGates: []string{}, Blockers: []string{}}
	if to <= from {
		out.Direction = "restart"
	}
	deps := map[string][]string{}
	for _, n := range nodes {
		if !n.Active() {
			continue
		}
		deps[n.ID] = n.Needs
		if out.Entry == "" && phaseFor(n.ID) == in.To && n.Kind != "wait" {
			out.Entry = n.ID
		}
	}
	if out.Entry == "" {
		return stageImpact{}, domain.ErrDenied
	}
	seen := map[string]bool{}
	var visit func(string) error
	visit = func(id string) error {
		needs, ok := deps[id]
		if !ok {
			return domain.ErrCorrupt
		}
		for _, d := range needs {
			if seen[d] {
				continue
			}
			seen[d] = true
			if e := visit(d); e != nil {
				return e
			}
		}
		return nil
	}
	if e := visit(out.Entry); e != nil {
		return stageImpact{}, e
	}
	for _, n := range nodes {
		if !seen[n.ID] {
			continue
		}
		out.Prerequisites = append(out.Prerequisites, n.ID)
		rec := r.Records[n.ID]
		gate := n.Kind == "wait" || n.Kind == "check" || n.Kind == "release-build"
		if gate {
			out.HardGates = append(out.HardGates, n.ID)
		}
		if rec.State != "succeeded" || !domain.Digest(rec.Output) || n.Kind == "wait" && rec.Approval == nil {
			out.Outstanding = append(out.Outstanding, n.ID)
		}
	}
	if len(out.Outstanding) > 0 {
		out.Blockers = append(out.Blockers, "unsatisfied_dependencies")
	}
	if in.To == "deploy" {
		out.Blockers = append(out.Blockers, "separate_release_approval_required")
	}
	return out, nil
}
func (q *request) stageIntent(t Ticket, p Plan, in stageRequest) (*stageImpact, error) {
	if t.Run == "" {
		return nil, domain.ErrWait
	}
	if p.Config.Tracker != "local" || observedTicket(q.t) {
		return nil, domain.ErrDenied
	}
	obs, e := q.observe(t, p)
	if e != nil {
		return nil, e
	}
	impact, e := stagePlan(obs.Run, in)
	if e != nil {
		return nil, e
	}
	return &impact, nil
}
