package phase

import (
	"slices"

	"github.com/obahamondev/Minka/internal/design"
	"github.com/obahamondev/Minka/internal/domain"
)

// ChangePlan is derived from two compiled designs at review time. It lists
// scope, not authority. No result or prior approval is transferred by it.
type ChangePlan struct {
	Criteria       []string `json:"impacted_criteria"`
	Replan         []string `json:"replan_tasks"`
	Unaffected     []string `json:"unaffected_tasks"`
	Retired        []string `json:"retired_tasks"`
	Checks         []string `json:"affected_checks"`
	RetiredChecks  []string `json:"retired_checks"`
	Review         []string `json:"review_topics"`
	SharedContract bool     `json:"shared_contract_changed"`
	Debt           *string  `json:"incremental_debt"`
}

type names map[string]bool

func (s names) add(list ...string) {
	for _, v := range list {
		s[v] = true
	}
}
func (s names) touches(list []string) bool {
	return slices.ContainsFunc(list, func(id string) bool { return s[id] })
}
func (s names) ordered() []string {
	list := make([]string, 0, len(s))
	for id := range s {
		list = append(list, id)
	}
	slices.Sort(list)
	return list
}

// The semantic diff comes directly from design.Diff. Treat any unexpected
// type conservatively, never as permission to keep a potentially stale task.
func affectedFacts(changes []design.Change, criteria, topics names) bool {
	shared := false
	for _, change := range changes {
		switch change.Kind {
		case "technical":
			switch change.ID {
			case "Tasks and dependencies", "Acceptance criteria": // compared by ID below
			case "Alternatives", "Open questions", "Limits and estimate", "Risk", "Rollout", "Rollback":
				topics.add("policy")
			default:
				shared = true
			}
		case "question":
			topics.add("clarification")
		case "functional":
			shared = true
		default:
			for _, v := range []any{change.Before, change.After} {
				switch x := v.(type) {
				case nil:
				case design.Node:
					criteria.add(x.Requirements...)
					topics.add("architecture", "security")
				case design.Edge:
					criteria.add(x.Requirements...)
					topics.add("interfaces", "security")
				case design.Store:
					topics.add("data", "migration", "security")
					for _, entity := range x.Entities {
						criteria.add(entity.Requirements...)
					}
				case design.Journey:
					criteria.add(x.Requirements...)
					topics.add("user_journey")
				default:
					shared = true
				}
			}
		}
	}
	return shared
}

// Impact compares stable IDs, follows changed dependencies and accounts for
// tasks writing the same files. Removing a writer also invalidates its peers.
func (p Plan) Impact(before Plan, delta design.Delta) (ChangePlan, error) {
	if p.Design.Project != before.Design.Project || p.Design.Revision == before.Design.Revision ||
		!domain.Digest(delta.Before) || !domain.Digest(delta.After) || delta.Before == delta.After {
		return ChangePlan{}, domain.ErrStale
	}
	criteria, topics, files, dirty := names{}, names{"qa": true}, names{}, names{}
	shared := affectedFacts(delta.Changes, criteria, topics)
	old := map[string]Criterion{}
	current := map[string]Criterion{}
	checks, retiredChecks, available := names{}, names{}, names{}
	for _, c := range before.Design.Criteria {
		old[c.ID] = c
	}
	for _, c := range p.Design.Criteria {
		current[c.ID] = c
		available.add(c.Check)
		if shared || old[c.ID] != c {
			criteria.add(c.ID)
		}
	}
	for _, c := range before.Design.Criteria {
		if _, ok := current[c.ID]; !ok {
			criteria.add(c.ID)
		}
		if !available[c.Check] {
			retiredChecks.add(c.Check)
		}
	}
	previous, proposed := map[string]Task{}, map[string]Task{}
	for _, task := range before.Delivery.OrderedTasks {
		previous[task.ID] = task
	}
	for _, task := range p.Delivery.OrderedTasks {
		proposed[task.ID] = task
	}
	retired := names{}
	for _, task := range before.Delivery.OrderedTasks {
		next, found := proposed[task.ID]
		if !found {
			retired.add(task.ID)
		}
		if !found || domain.Key(task) != domain.Key(next) || criteria.touches(task.Criteria) {
			dirty.add(task.ID)
			files.add(task.Files...)
			for _, id := range task.Criteria {
				if available[old[id].Check] {
					checks.add(old[id].Check)
				}
			}
		}
	}
	tasks := p.Delivery.OrderedTasks
	// Each nonterminal pass adds at least one dirty task or a new file.
	for pass := 0; pass <= len(tasks); pass++ {
		count := len(files) + len(dirty)
		for _, task := range tasks {
			if _, exists := previous[task.ID]; !exists || shared || dirty[task.ID] || dirty.touches(task.Needs) || criteria.touches(task.Criteria) || files.touches(task.Files) {
				dirty.add(task.ID)
				files.add(task.Files...)
			}
		}
		if count == len(files)+len(dirty) {
			break
		}
	}
	out := ChangePlan{SharedContract: shared, Retired: retired.ordered(), RetiredChecks: retiredChecks.ordered(), Review: topics.ordered(), Replan: []string{}, Unaffected: []string{}}
	for _, task := range tasks {
		if dirty[task.ID] {
			out.Replan = append(out.Replan, task.ID)
			criteria.add(task.Criteria...)
		} else {
			out.Unaffected = append(out.Unaffected, task.ID)
		}
	}
	for id, c := range current {
		if criteria[id] {
			checks.add(c.Check)
		}
	}
	out.Criteria = criteria.ordered()
	out.Checks = checks.ordered()
	return out, nil
}
