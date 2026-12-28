package store

import (
	"context"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/workflow"
)

type Child struct {
	ID, Summary string
	Needs       []string
}

// createChildren is the local tracker outbox consumer. Work items, initial
// events and the parent split transition commit together. No recursive split
// policy is inherited. External trackers require separate receipt handling.
func (t *transaction) createChildren(parent *Run, children []Child) error {
	if parent.Workflow.Mode != "fixture" || parent.Route != "split" || parent.Profile.Scenario != "split" || len(children) < 2 || len(children) > 10 {
		return domain.ErrDenied
	}
	defs := map[string]Child{}
	var nodes []workflow.Node
	for _, c := range children {
		defs[c.ID] = c
		nodes = append(nodes, workflow.Node{ID: c.ID, Needs: c.Needs})
	}
	ordered, e := workflow.Order(nodes)
	if e != nil {
		return e
	}
	parent.Children = map[string]string{}
	for _, n := range ordered {
		c := defs[n.ID]
		item := parent.Item
		item.Native = domain.Key(parent.ID, c.ID)
		item.External = c.ID
		item.Title = c.Summary
		item.URL = ""
		item.BlockedBy = nil
		for _, dep := range c.Needs {
			item.BlockedBy = append(item.BlockedBy, domain.Ref{Binding: item.Binding, Native: domain.Key(parent.ID, dep)})
		}
		if e = item.Validate(); e != nil {
			return e
		}
		p := parent.Profile
		p.Scenario = "green"
		pin := domain.Key(parent.Workflow, p, item)
		id := domain.Key(item.Ref.Key(), pin)
		if e = t.exec("INSERT INTO work_items VALUES(?,?,?,?,?,?,?,?)", item.Ref.Key(), item.Binding, item.Native, item.Project, item.Revision, item.Updated.UnixNano(), domain.Key(item), id); e != nil {
			return e
		}
		r := &Run{ID: id, Item: item, Profile: p, Pin: pin, Workflow: parent.Workflow, Created: t.now, Deadline: parent.Deadline, State: "queued", Records: map[string]Record{}}
		if len(item.BlockedBy) > 0 {
			r.State = "waiting"
			r.Reason = "dependencies"
		}
		if e = t.save(r, "intake", "child_created"); e != nil {
			return e
		}
		parent.Children[n.ID] = id
	}
	return nil
}
func (s *DB) Aggregate(ctx context.Context, id, subject string, verified map[string]string) error {
	return s.write(ctx, func(t *transaction) error {
		r, e := t.load(id)
		if e != nil {
			return e
		}
		if r.Workflow.Mode != "fixture" || r.Wait == nil || r.Wait.Node != "children" || subject != r.Wait.Subject || r.Wait.Expires <= t.now || len(r.Children) == 0 || len(r.Children) != len(verified) {
			return domain.ErrStale
		}
		for _, childID := range r.Children {
			child, e := t.load(childID)
			if e != nil {
				return e
			}
			var current string
			if e = t.row("SELECT current_run FROM work_items WHERE item_id=?", child.Item.Ref.Key()).Scan(&current); e != nil {
				return e
			}
			if childID != current || child.Item.Project != r.Item.Project || child.State != "fixture_verified" || verified[childID] == "" || verified[childID] != child.Records["verify_staging"].Output {
				return domain.ErrWait
			}
		}
		r.Wait = nil
		r.State = "report_delivered"
		r.Reason = "children_verified"
		r.Records["children"] = Record{Input: subject, State: "succeeded", Output: domain.Key(verified)}
		return t.save(r, "children", "aggregate_report")
	})
}
