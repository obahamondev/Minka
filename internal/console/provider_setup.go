package console

import (
	"github.com/obahamondev/Minka/internal/domain"
)

// TrackerSetup reports file metadata for one exact grant. It is not evidence
// of a working token, a membership, remote permissions or write consent.
type TrackerSetup struct {
	Provider         string `json:"provider,omitempty"`
	Read             string `json:"read"`
	Create           string `json:"create"`
	RepositoryPinned bool   `json:"repository_pinned"`
}

func (b *TrackerBindings) Inspect(workspace, project, actor, alias string) (TrackerSetup, error) {
	if b == nil || !slug.MatchString(alias) {
		return TrackerSetup{}, domain.ErrInvalid
	}
	for _, id := range []string{workspace, project, actor} {
		if !slug.MatchString(id) || len(id) != 26 {
			return TrackerSetup{}, domain.ErrInvalid
		}
	}
	g, ok := b.grants[domain.Key(workspace, project, actor, alias)]
	if !ok {
		return TrackerSetup{Read: "scoped_grant_required", Create: "unavailable"}, nil
	}
	check := func(ref string) string {
		if ref == "" {
			return "not_configured"
		}
		if b.available(ref) {
			return "metadata_checked"
		}
		return "reference_unavailable"
	}
	return TrackerSetup{Provider: g.Provider, Read: check(g.Read), Create: check(g.Create), RepositoryPinned: g.repository() != "" && g.Branch != "" && g.Base != ""}, nil
}
