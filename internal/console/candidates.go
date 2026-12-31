package console

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/design"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/guidance"
)

// A staged change has no ledger run or approval. Derive it from an immutable
// request instead of writing to the current ticket or a separate document tree.
type candidate struct {
	ticket   Ticket
	manifest design.Manifest
	files    artifacts.Bundle
	review   designRequest
}

func (q *request) priorDesign(t Ticket) (string, error) {
	var digest string
	e := q.tx.QueryRow("SELECT digest FROM designs WHERE workspace=? AND project=? AND ticket=? AND revision<=? ORDER BY revision DESC LIMIT 1", q.w, q.p, q.t, t.Scope.Revision).Scan(&digest)
	if errors.Is(e, sql.ErrNoRows) {
		return "", nil
	}
	return digest, e
}
func (q *request) candidate(t Ticket, p Plan, prop proposal, requestID string) (candidate, error) {
	var c candidate
	if prop.Candidate == nil || prop.Next == nil || !prop.Next.valid() || (p.Config.Tracker != "local") != (prop.Tracker != nil) || prop.Impact.Kind != guidance.Change ||
		!prop.Impact.RequiresApproval || prop.Impact.Scope != t.Scope || prop.Impact.WorkflowDigest != p.Workflow {
		return c, domain.ErrDenied
	}
	if n := prop.Impact.RestartNode; n != "triage" && n != "intake" && n != "spec" {
		return c, domain.ErrDenied
	}
	c.ticket = t
	if prop.Tracker != nil {
		_, _, source, err := q.trackerReview(t, p)
		if err != nil {
			return c, err
		}
		if source == nil || domain.Key(source) != domain.Key(prop.Tracker) {
			return c, domain.ErrStale
		}
		receipt := source.evidence(t)
		c.ticket.Import, c.ticket.Issue = &receipt.Source, &receipt.Issue
	}
	c.ticket.Scope.Revision++
	c.ticket.Draft = *prop.Next
	c.ticket.Run, c.ticket.Digest, c.ticket.State = "", "", "proposed"
	plan, e := q.compileReview(c.ticket, p, *prop.Candidate)
	if e != nil {
		return c, e
	}
	c.files = artifacts.Bundle{}
	c.manifest, e = plan.WriteReview(c.files, c.ticket.scope(p))
	if e != nil {
		return c, e
	}
	delta, e := q.compare(c.ticket, p, plan, c.manifest)
	if e != nil {
		return c, e
	}
	if delta == nil || len(delta.Changes) == 0 {
		return c, domain.ErrConflict
	}
	digest := c.manifest.Digest()
	base := fmt.Sprintf("%s/workspaces/%s/projects/%s/tickets/%s/proposals/%s/%d/%s/", api, q.w, q.p, q.t, requestID, c.ticket.Scope.Revision, digest)
	c.review = designRequest{"manual", digest, c.manifest.Subject(), c.manifest.Source, reviewURLs(base, digest), prop.Candidate.Criteria, delta}
	return c, nil
}

// Rebuild the exact four views and compare the complete canonical proposal.
// A renderer update, modified prior design or changed policy requires review.
func (q *request) checkedCandidate(x ReviewRequest, t Ticket, p Plan, prop proposal) (candidate, error) {
	if x.Kind != guidance.Change || x.Author != t.Creator || x.Revision != t.Scope.Revision || x.Subject != x.subject(t, p) || prop.Package == nil {
		return candidate{}, domain.ErrStale
	}
	c, e := q.candidate(t, p, prop, x.ID)
	if e != nil {
		return c, e
	}
	prop.Package = &c.review
	data, e := json.Marshal(prop)
	if e != nil || !bytes.Equal(data, x.Payload) {
		return candidate{}, domain.ErrStale
	}
	return c, nil
}
func (q *request) proposedDesign(id string, rev int64, digest string) (Ticket, design.Manifest, artifacts.Bundle, error) {
	var t Ticket
	var m design.Manifest
	x, e := readRequest(q.tx.QueryRow("SELECT "+inboxFields+" FROM inbox WHERE workspace=? AND project=? AND ticket=? AND id=?", q.w, q.p, q.t, id))
	if e != nil {
		return t, m, nil, e
	}
	if x.Kind != guidance.Change || x.Status != "pending" || x.Expires <= q.now || rev != x.Revision+1 {
		return t, m, nil, errScope
	}
	t, p, e := q.current(0)
	if e != nil {
		return t, m, nil, e
	}
	if q.active(t, p) != nil || t.Scope.Revision != x.Revision {
		return t, m, nil, domain.ErrStale
	}
	var prop proposal
	if domain.Strict(x.Payload, &prop) != nil || prop.Package == nil || prop.Package.Digest != digest {
		return t, m, nil, errScope
	}
	c, e := q.checkedCandidate(x, t, p, prop)
	return c.ticket, c.manifest, c.files, e
}
func (q *request) approvedDesign(c candidate, x ReviewRequest, p Plan) error {
	t, actual, e := q.current(c.ticket.Scope.Revision)
	if e != nil {
		return e
	}
	if actual.Digest != p.Digest || t.scope(p) != c.manifest.Scope {
		return domain.ErrStale
	}
	digest := c.manifest.Digest()
	if _, e = design.Verify(c.files, t.scope(p), digest); e != nil {
		return e
	}
	raw, e := json.Marshal(c.files)
	if e != nil || len(raw) > 1536<<10 {
		return domain.ErrBudget
	}
	if _, e = q.tx.Exec("INSERT INTO designs VALUES(?,?,?,?,?,?,?,?)", q.w, q.p, q.t, t.Scope.Revision, digest, raw, x.Author, q.now); e != nil {
		return e
	}
	return q.emit(t.Scope.Revision, "design_change_approved", "spec", "planned", digest)
}
