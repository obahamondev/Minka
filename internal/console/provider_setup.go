package console

import (
	"time"

	"github.com/obahamondev/Minka/internal/domain"
)

// TrackerSetup reports file metadata for one exact grant. It is not evidence
// of a working token, a membership, remote permissions or write consent.
type TrackerSetup struct {
	IssueNumber      int64  `json:"issue_number,omitempty"`
	ReadUntil        int64  `json:"read_until,omitempty"`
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
	v := TrackerSetup{Provider: g.Provider, Read: check(g.Read), Create: check(g.Create), RepositoryPinned: g.repository() != "" && g.Branch != "" && g.Base != ""}
	if l := g.Issue; l != nil {
		v.IssueNumber, v.ReadUntil = l.Number, l.Until
		if !g.active(time.Now().Unix()) {
			v.Read = "reader_expired"
		}
	}
	return v, nil
}
