package console

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/design"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/phase"
)

type reviewDelta struct {
	design.Delta
	Impact *phase.ChangePlan `json:"impact,omitempty"`
}

// Imported plans are explicitly manual review inputs. Only the runtime
// can produce a session proof, a gate subject or developer permission.
type designRequest struct {
	Origin   string            `json:"origin"`
	Digest   string            `json:"manifest_digest"`
	Subject  string            `json:"review_subject"`
	Source   string            `json:"spec_digest"`
	Links    object            `json:"links"`
	Criteria []phase.Criterion `json:"criteria"`
	Diff     *reviewDelta      `json:"diff,omitempty"`
}

func (t Ticket) scope(p Plan) design.Scope {
	i := t.item(p)
	return design.Scope{Workspace: t.Scope.Workspace, Project: t.Scope.Project, Ticket: i.Native, Revision: i.Revision, Input: domain.Key(i), Policy: p.Digest}
}
func (t Ticket) matches(d phase.Design, p Plan) bool {
	if d.Project != t.Scope.Project || d.Revision != t.scope(p).Revision || d.Base != p.Config.Base || d.Target != p.Config.Target || d.Build != p.Config.Build ||
		d.Requirement != strings.Join(t.Draft.Requirements, " ") || len(d.Criteria) != len(t.Draft.Criteria) || d.Destructive || d.ProductionChange || d.NewScope || d.NewRegion {
		return false
	}
	for i, x := range d.Criteria {
		if x.ID != fmt.Sprintf("AC-%02d", i+1) || x.Expected != t.Draft.Criteria[i] {
			return false
		}
	}
	return true
}
func (q *request) loadDesign(t Ticket, p Plan, digest string) (design.Manifest, artifacts.Bundle, error) {
	if observedTicket(q.t) {
		return q.portableDesign(t, digest)
	}
	var raw []byte
	e := q.tx.QueryRow("SELECT bundle FROM designs WHERE workspace=? AND project=? AND ticket=? AND revision=? AND digest=?", q.w, q.p, q.t, t.Scope.Revision, digest).Scan(&raw)
	if e != nil {
		return design.Manifest{}, nil, e
	}
	var b artifacts.Bundle
	if domain.Strict(raw, &b) != nil {
		return design.Manifest{}, nil, domain.ErrCorrupt
	}
	m, e := design.Verify(b, t.scope(p), digest)
	if e != nil || len(b) != len(m.Files)+1 {
		return design.Manifest{}, nil, domain.ErrCorrupt
	}
	return m, b, nil
}
func (q *request) compileReview(t Ticket, p Plan, d phase.Design) (phase.Plan, error) {
	g, e := p.Config.graph(q.c.graph)
	if e != nil || !t.matches(d, p) || domain.Key(d.Budget) != domain.Key(g.Defaults.Budget) {
		return phase.Plan{}, domain.ErrDenied
	}
	return d.Compile(p.policy(q.p, g))
}
func (q *request) compare(t Ticket, p Plan, plan phase.Plan, m design.Manifest) (*reviewDelta, error) {
	var rev int64
	var digest string
	e := q.tx.QueryRow(`SELECT revision,digest FROM designs WHERE workspace=? AND project=? AND ticket=? AND revision<? ORDER BY revision DESC LIMIT 1`, q.w, q.p, q.t, t.Scope.Revision).Scan(&rev, &digest)
	if errors.Is(e, sql.ErrNoRows) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	prior, priorPlan, e := q.current(rev)
	if e != nil {
		return nil, e
	}
	if p.Digest != priorPlan.Digest {
		return nil, domain.ErrStale
	}
	prev, art, e := q.loadDesign(prior, priorPlan, digest)
	if e != nil {
		return nil, e
	}
	var d phase.Design
	if art.Decode("architecture.json", &d) != nil {
		return nil, domain.ErrCorrupt
	}
	old, e := q.compileReview(prior, priorPlan, d)
	if e != nil {
		return nil, e
	}
	delta, e := design.Diff(prev, m, d.Review, plan.Design.Review, old.Sections(), plan.Sections())
	if e != nil {
		return nil, e
	}
	impact, e := plan.Impact(old, delta)
	if e != nil {
		return nil, e
	}
	return &reviewDelta{delta, &impact}, nil
}

const manualPreview = "console.design.preview.v1"

// Parse the original editor input here, before any browser JSON conversion
// can discard duplicate keys. Check both the typed and submitted forms.
func decodeDesignSource(source string) (*phase.Design, error) {
	var d phase.Design
	if domain.Strict([]byte(source), &d) != nil || domain.Sensitive([]byte(source)) {
		return nil, domain.ErrInvalid
	}
	normalized, err := json.Marshal(&d)
	if err != nil || domain.Sensitive(normalized) {
		return nil, domain.ErrInvalid
	}
	return &d, nil
}

func importDesign(q *request) (any, error) {
	preview := q.r.Pattern == "POST "+ticket+"/designs/preview"
	var v struct {
		Origin   string        `json:"origin"`
		Revision int64         `json:"revision"`
		Input    string        `json:"revision_digest"`
		Policy   string        `json:"policy_digest"`
		Design   *phase.Design `json:"design"`
		Source   string        `json:"design_json"`
		Preview  string        `json:"preview_digest"`
		Manifest string        `json:"manifest_digest"`
		Accepted bool          `json:"accepted"`
	}
	if q.decode(&v) != nil || v.Origin != "manual" || (v.Design == nil) == (v.Source == "") {
		return nil, domain.ErrInvalid
	}
	t, p, e := q.current(0)
	if e != nil {
		return nil, e
	}
	if p.Config.Tracker != "local" && t.Issue == nil {
		return nil, domain.ErrWait
	}
	if t.Creator != q.who.User.ID {
		return nil, domain.ErrDenied
	}
	if blocked, err := q.needsSourceReview(t, p); err != nil {
		return nil, err
	} else if blocked {
		return nil, domain.ErrWait
	}
	if e = q.active(t, p); e != nil || v.Revision != t.Scope.Revision || t.Digest != v.Input || p.Digest != v.Policy {
		return nil, domain.ErrStale
	}
	// The browser submits the original document as text so duplicate keys and
	// case collisions reach the same strict decoder as a native API request.
	// The existing typed import is still an unapproved review input.
	if preview || v.Design != nil {
		if preview && v.Design != nil || v.Preview != "" || v.Manifest != "" || v.Accepted {
			return nil, domain.ErrInvalid
		}
	}
	if v.Source != "" {
		v.Design, e = decodeDesignSource(v.Source)
		if e != nil {
			return nil, e
		}
		if !preview && (!v.Accepted || !domain.Digest(v.Manifest) || !domain.Digest(v.Preview)) {
			return nil, domain.ErrDenied
		}
	}
	plan, e := q.compileReview(t, p, *v.Design)
	if e != nil {
		return nil, e
	}
	b := artifacts.Bundle{}
	m, e := plan.WriteReview(b, t.scope(p))
	if e != nil {
		return nil, e
	}
	digest := m.Digest()
	raw, e := json.Marshal(b)
	if e != nil || len(raw) > 1536<<10 {
		return nil, domain.ErrBudget
	}
	delta, e := q.compare(t, p, plan, m)
	if e != nil {
		return nil, e
	}
	if v.Source != "" {
		binding := []string{domain.Hash([]byte(v.Source)), digest}
		if preview {
			var exists bool
			if err := q.tx.QueryRow("SELECT EXISTS(SELECT 1 FROM designs WHERE workspace=? AND project=? AND ticket=? AND revision=?)", q.w, q.p, q.t, v.Revision).Scan(&exists); err != nil {
				return nil, err
			}
			if exists {
				return nil, domain.ErrConflict
			}
			pin, err := q.boundPreview(manualPreview, t, p, binding, q.r.Header.Get("Idempotency-Key"), q.now)
			if err != nil {
				return nil, err
			}
			return object{"origin": "manual", "revision": v.Revision, "preview_digest": pin, "manifest_digest": digest,
				"spec_digest": m.Source, "expires": q.now + previewLifetime, "files": len(m.Files), "risk": v.Design.Risk,
				"criteria": len(v.Design.Criteria), "tasks": len(v.Design.Tasks), "diff": delta, "execution_authorized": false}, nil
		}
		if v.Manifest != digest {
			return nil, domain.ErrStale
		}
		if err := q.verifyPreview(manualPreview, t, p, binding, v.Preview); err != nil {
			return nil, err
		}
	}
	out := designRequest{"manual", digest, m.Subject(), m.Source, q.reviewLinks(v.Revision, digest), v.Design.Criteria, delta}
	var existing string
	e = q.tx.QueryRow("SELECT digest FROM designs WHERE workspace=? AND project=? AND ticket=? AND revision=?", q.w, q.p, q.t, v.Revision).Scan(&existing)
	switch {
	case errors.Is(e, sql.ErrNoRows):
		if _, e = q.tx.Exec("INSERT INTO designs VALUES(?,?,?,?,?,?,?,?)", q.w, q.p, q.t, v.Revision, digest, raw, q.who.User.ID, q.now); e != nil {
			return nil, e
		}
		if e = q.emit(v.Revision, "manual_design_imported", "spec", "planned", digest); e != nil {
			return nil, e
		}
	case e != nil:
		return nil, e
	case existing != digest:
		return nil, domain.ErrConflict
	default:
		prior, e := readRequest(q.tx.QueryRow("SELECT "+inboxFields+` FROM inbox WHERE workspace=? AND project=? AND ticket=? AND revision=? AND kind='design' ORDER BY rowid DESC LIMIT 1`, q.w, q.p, q.t, v.Revision))
		if errors.Is(e, sql.ErrNoRows) {
			// Designs adopted in a change review already have an independent
			// decision. Return that receipt without opening a second approval.
			return readRequest(q.tx.QueryRow("SELECT "+inboxFields+` FROM inbox WHERE workspace=? AND project=? AND ticket=? AND revision=? AND kind='change' AND status='approved'
 AND subject=(SELECT approval FROM revisions WHERE workspace=? AND project=? AND ticket=? AND revision=?)`, q.w, q.p, q.t, v.Revision-1, q.w, q.p, q.t, v.Revision))
		}
		if e != nil {
			return nil, e
		}
		if prior.Status != "pending" || prior.Expires > q.now {
			return prior, nil
		}
	}
	return q.requestReview(t, p, "design", out)
}

// The stored path is never concatenated with a filesystem root. Every read,
// including a diagram, a locale switch or a download, rechecks membership.
func (c *Server) exportDesign(w http.ResponseWriter, r *http.Request) {
	q := request{c: c, r: r, w: r.PathValue("workspace"), p: r.PathValue("project"), t: r.PathValue("ticket")}
	rev, e := strconv.ParseInt(r.PathValue("revision"), 10, 64)
	digest, name := r.PathValue("digest"), r.PathValue("file")
	if e != nil || rev < 1 || !domain.Digest(digest) || !slug.MatchString(name) {
		fail(w, errScope)
		return
	}
	var raw []byte
	var media string
	e = c.s.write(r.Context(), func(tx *sql.Tx) error {
		q.tx = tx
		q.now = c.s.now().Unix()
		var e error
		if q.who, e = authenticate(tx, r, q.now); e != nil {
			return e
		}
		if e = q.authorize("viewer"); e != nil {
			return e
		}
		var t Ticket
		var man design.Manifest
		var b artifacts.Bundle
		if requestID := r.PathValue("request"); requestID != "" {
			t, man, b, e = q.proposedDesign(requestID, rev, digest)
		} else {
			var p Plan
			t, p, e = q.current(rev)
			if e == nil {
				man, b, e = q.loadDesign(t, p, digest)
			}
		}
		if e != nil {
			return e
		}
		if name == design.Download {
			raw, e = design.Archive(b, man.Scope, digest)
			if e != nil {
				return e
			}
			media = "application/zip"
			return audit(q.tx, q.who.User.ID, "review_archive_export", domain.Key(t.Scope, digest), domain.Hash(raw), q.now)
		}
		media = man.Files[name].Media
		raw = b[name]
		if name == design.Index {
			media = "application/json"
		}
		if media == "" || len(raw) == 0 {
			return errScope
		}
		return audit(q.tx, q.who.User.ID, "review_export", domain.Key(t.Scope), domain.Hash(raw), q.now)
	})
	if e != nil {
		fail(w, e)
		return
	}
	if media == "text/html" || media == "image/svg+xml" {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
	}
	if media != "text/html" {
		w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	}
	if media != "application/zip" {
		media += "; charset=utf-8"
	}
	w.Header().Set("Content-Type", media)
	w.Header().Set("X-Minka-Manifest", digest)
	w.Header().Set("X-Minka-Digest", domain.Hash(raw))
	_, _ = w.Write(raw)
}
