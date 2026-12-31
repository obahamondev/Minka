package console

import (
	"database/sql"
	"errors"
	"slices"

	"github.com/obahamondev/Minka/internal/design"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/guidance"
	"github.com/obahamondev/Minka/internal/phase"
)

const previewLifetime int64 = 900

type guidanceInput struct {
	Source    string         `json:"proposed_design_json"`
	Tracker   *trackerIntent `json:"tracker_change,omitempty"`
	Stage     *stageRequest  `json:"transition,omitempty"`
	Revision  int64          `json:"revision"`
	Digest    string         `json:"revision_digest"`
	Message   string         `json:"message"`
	Reason    string         `json:"justification"`
	Restart   string         `json:"restart_node"`
	After     []string       `json:"after"`
	Candidate *phase.Design  `json:"proposed_design"`
	Preview   string         `json:"preview_digest"`
	Accepted  bool           `json:"accepted"`
}

// Keep the exact editor bytes bound to confirmation. Only the validated
// design becomes part of the review. Existing typed clients keep their pin.
func (v guidanceInput) binding(prop proposal) any {
	if v.Source == "" {
		return prop
	}
	return []any{prop, domain.Hash([]byte(v.Source))}
}

func (q *request) planGuidance(t Ticket, p Plan, v guidanceInput) (proposal, error) {
	g, e := p.Config.graph(q.c.graph)
	if e != nil {
		return proposal{}, e
	}
	var stage *stageImpact
	if v.Stage != nil {
		stage, e = q.stageIntent(t, p, *v.Stage)
		if e != nil {
			return proposal{}, e
		}
		v.Restart = stage.Entry
	}
	req := guidance.Request{Message: v.Message, Justification: v.Reason, RestartNode: v.Restart, Before: t.Draft.Criteria, After: v.After}
	var source *trackerImpact
	if v.Tracker != nil {
		if p.Config.Tracker == "local" || t.Issue == nil || v.Stage != nil || v.Restart != "intake" || v.Reason == "" || v.After != nil ||
			!domain.Digest(v.Tracker.ID) || !v.Tracker.Draft.valid() || domain.Key(v.Tracker.Draft) == domain.Key(t.Draft) {
			return proposal{}, domain.ErrInvalid
		}
		_, _, source, e = q.trackerReview(t, p)
		if e != nil {
			return proposal{}, e
		}
		if source == nil || source.ID != v.Tracker.ID {
			return proposal{}, domain.ErrStale
		}
		req.After = v.Tracker.Draft.Criteria
	}
	impact, e := guidance.Plan(t.Scope, req, g)
	if e != nil {
		return proposal{}, e
	}
	prop := proposal{Tracker: source, Stage: stage, Message: v.Message, Justification: v.Reason, Impact: impact, RequestedNode: v.Restart, RequestedCriteria: v.After}
	if impact.Kind != guidance.Change {
		if v.Candidate != nil {
			return proposal{}, domain.ErrInvalid
		}
		return prop, nil
	}
	if p.Config.Tracker != "local" && source == nil {
		return proposal{}, domain.ErrWait
	}
	next := t.Draft
	if source != nil {
		next = v.Tracker.Draft
	} else if v.After != nil && !slices.Equal(v.After, t.Draft.Criteria) {
		next.Criteria = v.After
	} else {
		next.Context += "\n" + v.Message
	}
	if !next.valid() {
		return proposal{}, domain.ErrInvalid
	}
	prop.Next = &next
	prior, e := q.priorDesign(t)
	if e != nil {
		return proposal{}, e
	}
	if prior != "" {
		if !slices.Contains([]string{"intake", "triage", "spec"}, impact.RestartNode) {
			req.RestartNode = "spec"
			prop.Impact, e = guidance.Plan(t.Scope, req, g)
			if e != nil {
				return proposal{}, e
			}
		}
		prop.Candidate = v.Candidate
	} else if v.Candidate != nil {
		return proposal{}, domain.ErrStale
	}
	return prop, nil
}

// The command receipt is committed by once() in the same transaction as the
// preview. Include the current membership generation so a later re-grant
// cannot revive a previously issued confirmation.
const guidancePreview = "console.guidance.preview.v1"

func (q *request) boundPreview(purpose string, t Ticket, p Plan, value any, key string, created int64) (string, error) {
	var membership int64
	if e := q.tx.QueryRow("SELECT version FROM workspaces WHERE id=?", q.w).Scan(&membership); e != nil {
		return "", e
	}
	return domain.Key(purpose, t.Scope, t.Creator, membership, t.Digest, p.Digest, value, key, created), nil
}

func (q *request) previewKey(actor, pin string) (string, int64, error) {
	var key string
	var created int64
	// Scope and user use the same dimensions as request.once. Only the
	// authenticated creator's recent previews at this exact ticket qualify.
	scope := domain.Key(q.r.Pattern+"/preview", q.r.URL.Path+"/preview")
	e := q.tx.QueryRow(`SELECT request_key,created FROM commands WHERE user_id=? AND scope=?
        AND created>? AND created<=? AND json_extract(CAST(result AS TEXT),'$.preview_digest')=? LIMIT 1`,
		actor, scope, q.now-previewLifetime, q.now, pin).Scan(&key, &created)
	if errors.Is(e, sql.ErrNoRows) {
		return "", 0, domain.ErrStale
	}
	return key, created, e
}

func (q *request) verifyPreview(purpose string, t Ticket, p Plan, value any, pin string) error {
	key, created, e := q.previewKey(t.Creator, pin)
	if e != nil {
		return e
	}
	digest, e := q.boundPreview(purpose, t, p, value, key, created)
	if e != nil {
		return e
	}
	if digest != pin {
		return domain.ErrStale
	}
	return nil
}

func (q *request) requirePreview(t Ticket, p Plan, prop proposal, v guidanceInput) error {
	if !v.Accepted || !domain.Digest(v.Preview) {
		return domain.ErrDenied
	}
	if e := q.verifyPreview(guidancePreview, t, p, v.binding(prop), v.Preview); e != nil {
		return e
	}
	digest := v.Preview
	// A transport retry uses the same Idempotency-Key and replays the result
	// before entering this function. Reusing the preview under a new key fails.
	var used int
	e := q.tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM inbox WHERE workspace=? AND project=? AND ticket=? AND revision=?
        AND kind='change' AND json_extract(CAST(proposal AS TEXT),'$.preview_digest')=?)`,
		q.w, q.p, q.t, t.Scope.Revision, digest).Scan(&used)
	if e != nil {
		return e
	}
	if used != 0 {
		return domain.ErrConflict
	}
	return nil
}

func processGuidance(q *request, preview bool) (any, error) {
	var v guidanceInput
	if q.decode(&v) != nil || !design.Text(v.Message, 2048) || v.Reason != "" && !design.Text(v.Reason, 2048) ||
		preview && (v.Preview != "" || v.Accepted) {
		return nil, domain.ErrInvalid
	}
	transition := q.r.Pattern == "POST "+ticket+"/transitions/preview" || q.r.Pattern == "POST "+ticket+"/transitions"
	if transition != (v.Stage != nil) || transition && (v.Reason == "" || v.Restart != "" || v.After != nil) {
		return nil, domain.ErrInvalid
	}
	t, p, e := q.current(0)
	if e != nil {
		return nil, e
	}
	if v.Revision != t.Scope.Revision || v.Digest != t.Digest {
		return nil, domain.ErrStale
	}
	if (transition || v.Tracker != nil) && t.Creator != q.who.User.ID {
		return nil, domain.ErrDenied
	}
	if e = q.active(t, p); e != nil {
		return nil, e
	}
	if v.Source != "" {
		if v.Candidate != nil {
			return nil, domain.ErrInvalid
		}
		v.Candidate, e = decodeDesignSource(v.Source)
		if e != nil {
			return nil, e
		}
	}
	prop, e := q.planGuidance(t, p, v)
	if e != nil {
		return nil, e
	}
	kind := prop.Impact.Kind
	if kind != guidance.Clarification && t.Creator != q.who.User.ID {
		return nil, domain.ErrDenied
	}
	if kind != guidance.Change && (v.Accepted || v.Preview != "") {
		return nil, domain.ErrStale
	}
	out := object{"impact": prop.Impact, "current_criteria": t.Draft.Criteria, "continued": false, "execution_authorized": false}
	if preview || kind == guidance.Change {
		ctx, e := q.reviewContext(t, p, prop.Impact.Affected)
		if e != nil {
			return nil, e
		}
		out["budget"], out["warnings"], out["affected_outputs"] = ctx.Budget, ctx.Warnings, ctx.Outputs
		out["remaining_checks"] = ctx.Remaining
		if prop.Stage != nil {
			if ctx.Budget.RunVersion != prop.Stage.Input.RunVersion {
				return nil, domain.ErrStale
			}
			out["transition"] = prop.Stage
			if len(prop.Stage.Blockers) > 0 {
				if !preview {
					return nil, domain.ErrWait
				}
				out["next"] = "resolve_blockers"
				return out, nil
			}
		}
		if kind == guidance.Change {
			prop.Context = &ctx
			out["proposed_draft"] = prop.Next
			if prop.Tracker != nil {
				out["tracker_change"] = prop.Tracker
			}
			if ctx.Prior != "" {
				out["before"] = ctx.Prior
				if prop.Candidate == nil {
					if v.Accepted || v.Preview != "" {
						return nil, domain.ErrStale
					}
					out["next"] = "provide_design"
					return out, nil
				}
				// Compile for validation and preview only. Candidate links are
				// issued once a pending Inbox record exists.
				staged, e := q.candidate(t, p, prop, "preview")
				if e != nil {
					return nil, e
				}
				ctx.Manifest, ctx.Delta = staged.review.Digest, domain.Key(staged.review.Diff)
				out["delta"], out["manifest_digest"] = staged.review.Diff, ctx.Manifest
			}
			if len(ctx.Budget.Blockers) > 0 {
				if !preview {
					return nil, domain.ErrWait
				}
				out["next"] = "resolve_blockers"
				return out, nil
			}
			if preview {
				digest, e := q.boundPreview(guidancePreview, t, p, v.binding(prop), q.r.Header.Get("Idempotency-Key"), q.now)
				if e != nil {
					return nil, e
				}
				out["preview_digest"], out["expires"], out["next"] = digest, q.now+previewLifetime, "confirm_change"
				return out, nil
			}
			if e = q.requirePreview(t, p, prop, v); e != nil {
				return nil, e
			}
			prop.PreviewDigest, prop.Accepted = v.Preview, true
		}
	}
	if kind == guidance.Clarification {
		out["next"] = "clarify"
		return out, nil
	}
	if preview {
		out["next"] = "answer_question"
		return out, nil
	}
	x, e := q.requestReview(t, p, kind, prop)
	if e != nil {
		return nil, e
	}
	out["request"], out["next"] = x, "review_inbox"
	return out, nil
}

// Recompute the impact from pinned inputs and fresh accounting, independently
// of the actor making the decision. The staged design is verified separately.
func (q *request) verifyChange(t Ticket, p Plan, prop proposal) error {
	if !prop.Accepted || !domain.Digest(prop.PreviewDigest) || prop.Context == nil {
		return domain.ErrStale
	}
	v := guidanceInput{Message: prop.Message, Reason: prop.Justification, Restart: prop.RequestedNode, After: prop.RequestedCriteria, Candidate: prop.Candidate}
	if prop.Tracker != nil {
		v.Tracker = &trackerIntent{ID: prop.Tracker.ID, Draft: *prop.Next}
	}
	if prop.Stage != nil {
		v.Stage = &prop.Stage.Input
	}
	rebuilt, e := q.planGuidance(t, p, v)
	if e != nil {
		return e
	}
	context, e := q.reviewContext(t, p, rebuilt.Impact.Affected)
	if e != nil {
		return e
	}
	if rebuilt.Stage != nil && (len(rebuilt.Stage.Blockers) > 0 || context.Budget.RunVersion != rebuilt.Stage.Input.RunVersion) {
		return domain.ErrStale
	}
	if len(context.Budget.Blockers) > 0 {
		return domain.ErrWait
	}
	if prop.Package != nil {
		context.Manifest, context.Delta = prop.Package.Digest, domain.Key(prop.Package.Diff)
	}
	rebuilt.Context, rebuilt.Package, rebuilt.Accepted, rebuilt.PreviewDigest = &context, prop.Package, true, prop.PreviewDigest
	if domain.Key(rebuilt) != domain.Key(prop) {
		return domain.ErrStale
	}
	return nil
}
