package console

import (
	"strings"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/portable"
)

// The owner-only shape is separate from the original PilotTarget wire
// encoding. Its digest detects a mixed selection. It conveys no authority.
type EvidenceTarget struct {
	Schema    string `json:"schema"`
	Workspace string `json:"workspace"`
	Project   string `json:"project"`
	Owner     string `json:"owner"`
	Policy    string `json:"policy"`
	Digest    string `json:"digest"`
}

const evidenceTargetSchema = "minka.evidence.destination.v1"

func (v EvidenceTarget) Target() (PilotTarget, error) {
	t := PilotTarget{Workspace: v.Workspace, Project: v.Project, Owner: v.Owner, Policy: v.Policy}
	if v.Schema != evidenceTargetSchema || !domain.Digest(v.Digest) || v.Digest != t.Pin() {
		return PilotTarget{}, domain.ErrInvalid
	}
	return t, nil
}

func portablePolicy(p Plan) bool {
	return p.Config.Tracker == "local" && strings.EqualFold(p.Config.Repository, portable.Repository)
}

// The owner receives only the current routing parameters, never file paths,
// provider IDs, proof contents, or a way to submit evidence through HTTP.
func (q *request) evidenceTarget(p Plan) (*EvidenceTarget, error) {
	if q.role != "owner" || !portablePolicy(p) {
		return nil, nil
	}
	t := PilotTarget{Workspace: q.w, Project: q.p, Owner: q.who.User.ID, Policy: p.Digest}
	var owner string
	if err := q.tx.QueryRow("SELECT owner_id FROM workspaces WHERE id=?", q.w).Scan(&owner); err != nil {
		return nil, err
	}
	if t.Owner != owner || t.Pin() == "" {
		return nil, domain.ErrCorrupt
	}
	return &EvidenceTarget{Schema: evidenceTargetSchema, Workspace: t.Workspace, Project: t.Project, Owner: t.Owner, Policy: t.Policy, Digest: t.Pin()}, nil
}
