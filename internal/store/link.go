package store

import (
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/workflow"
	"slices"
)

// linkChildren binds a manually approved split to independent, already
// admitted tracker runs. It cannot mint identities or create tracker work.
func (t *transaction) linkChildren(parent *Run, children []Child, links map[string]string) error {
	if parent.Route != "split" || parent.Workflow.Mode != "preview" && parent.Workflow.Mode != "production" || len(children) < 2 || len(children) > 10 || len(children) != len(links) {
		return domain.ErrDenied
	}
	ok, e := t.granted(parent, "split")
	if e != nil {
		return e
	}
	if !ok {
		return domain.ErrStale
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
	seen := map[string]bool{parent.ID: true}
	selected := map[string]domain.Ref{}
	parent.Children = map[string]string{}
	for _, n := range ordered {
		id := links[n.ID]
		if !domain.Digest(id) || seen[id] {
			return domain.ErrDenied
		}
		seen[id] = true
		c, e := t.load(id)
		if e != nil {
			return e
		}
		if c.Profile != parent.Profile || c.Workflow.Hash() != parent.Workflow.Hash() || c.Item.Binding != parent.Item.Binding || c.Item.Title != defs[n.ID].Summary || c.Item.Disposition() != "ready" || c.Route != "" || c.Item.Ref == parent.Item.Ref || c.State == "blocked" || c.Terminal() && parent.ChildProof(c) == "" {
			return domain.ErrDenied
		}
		var current string
		if e = t.row("SELECT current_run FROM work_items WHERE item_id=?", c.Item.Ref.Key()).Scan(&current); e != nil {
			return e
		}
		if current != id {
			return domain.ErrStale
		}
		// The ordered plan and declared dependencies must agree exactly.
		if len(c.Item.BlockedBy) != len(n.Needs) {
			return domain.ErrConflict
		}
		for _, dep := range n.Needs {
			if !slices.Contains(c.Item.BlockedBy, selected[dep]) {
				return domain.ErrConflict
			}
		}
		selected[n.ID] = c.Item.Ref
		parent.Children[n.ID] = id
	}
	return nil
}

// ChildProof keeps example, preview and synchronized production results apart.
func (r *Run) ChildProof(c *Run) string {
	if r == nil || c == nil || r.Route != "split" || r.ID == c.ID || c.Item.Project != r.Item.Project || c.Item.Binding != r.Item.Binding || c.Workflow.Hash() != r.Workflow.Hash() || c.Route != "" {
		return ""
	}
	node := "verify_staging"
	switch r.Workflow.Mode {
	case "fixture":
		if c.State != "fixture_verified" {
			return ""
		}
	case "preview":
		if c.State != "staging_verified" || c.Profile != r.Profile {
			return ""
		}
	case "production":
		if c.State != "done" || c.Profile != r.Profile {
			return ""
		}
		node = "verify_production"
	default:
		return ""
	}
	rec := c.Records[node]
	if rec.State != "succeeded" || !domain.Digest(rec.Output) {
		return ""
	}
	return rec.Output
}
