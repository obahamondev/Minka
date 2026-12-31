package engine

import (
	"context"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/phase"
	"github.com/obahamondev/Minka/internal/store"
)

// ResolveChildren reads the operator's mapping from an approved gate
// subject to existing runs. It never receives a model-supplied identity.
type ResolveChildren func(context.Context, store.Lease, string) (map[string]string, error)

func linkSplit(ctx context.Context, s *Step, lookup ResolveChildren) error {
	if lookup == nil || s.Node.ID != "split" || s.Node.Kind != "broker" || s.Run.Route != "split" {
		return domain.ErrDenied
	}
	var triage phase.Triage
	if s.Inputs["triage"].Decode("triage.json", &triage) != nil {
		return domain.ErrCorrupt
	}
	route, e := triage.RouteFor(s.Run.Item)
	gate := s.Run.Records["split_gate"].Output
	if e != nil || route != "split" || !domain.Digest(gate) {
		return domain.ErrDenied
	}
	links, e := lookup(ctx, s.Lease, gate)
	if e != nil {
		return e
	}
	if len(links) != len(triage.Children) {
		return domain.ErrConflict
	}
	for _, child := range triage.Children {
		if !domain.Digest(links[child.ID]) {
			return domain.ErrDenied
		}
		s.Result.Children = append(s.Result.Children, store.Child(child))
	}
	s.Result.Links = links
	return s.Output.JSON("links.json", links)
}
