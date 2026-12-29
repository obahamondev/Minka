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
func runStage(r *store.Run) string {
	if r.Active != "" {
		return phaseFor(r.Active)
	}
	if r.Wait != nil && r.Wait.Node != "" {
		return phaseFor(r.Wait.Node)
	}
	last := "intake"
	for _, n := range r.Nodes() {
		if !n.Active() {
			continue
		}
		last = phaseFor(n.ID)
		if r.Records[n.ID].State != "succeeded" {
			return last
		}
	}
	return last
}

// A page shares one private ledger handle. Validate every selected run
// against its own immutable item and policy before disclosing its state.
func (q *request) projectStages(rows []object, measure bool) error {
	var db *store.DB
	ctx := q.r.Context()
	plans := make(map[int64]Plan)
	for _, row := range rows {
		id, _ := row["run_id"].(string)
		ticket, _ := row["ticket"].(string)
		if id == "" || observedTicket(ticket) {
			continue
		}
		if db == nil {
			if !slug.MatchString(q.p) || !private(filepath.Join(q.c.s.root, "runs-"+q.p, "state.sqlite"), false) {
				return errMethod
			}
			var e error
			db, e = q.c.s.ledger(ctx, q.p)
			if e != nil {
				return errMethod
			}
			defer db.Close()
		}
		sub := *q
		sub.t = row["ticket"].(string)
		t, p, e := sub.pageTicket(row["revision"].(int64), plans)
		if e != nil {
			return e
		}
		var r *store.Run
		if measure {
			obs, err := db.Observe(ctx, id, t.item(p), sub.profile(p), p.Workflow)
			if err != nil {
				return err
			}
			r = obs.Run
			row["usage"] = usageView(obs.Budget)
			row["measurement"] = measureRun(t, p, obs, q.now)
		} else {
			r, e = db.Load(ctx, id)
		}
		if e != nil {
			return e
		}
		if r.ID != id || t.Run != id || r.Version < 1 || r.Profile != sub.profile(p) || r.Workflow.Hash() != p.Workflow || domain.Key(r.Item) != domain.Key(t.item(p)) {
			return domain.ErrCorrupt
		}
		row["phase"], row["run_version"], row["run_state"], row["policy_digest"] = runStage(r), r.Version, r.State, p.Digest
		row["can_preview_transition"] = row["read_only"] != true && t.Creator == q.who.User.ID && ranks[q.role] >= ranks["editor"] && p.Config.Tracker == "local" && r.Route == ""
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
