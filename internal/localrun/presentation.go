package localrun

import (
	"context"
	"encoding/json"
	"fmt"
	"io"

	"github.com/obahamondev/Minka/internal/domain"
)

// The native window can close without completing its rehearsal. Emit success
// only when its completion record agrees with the durable, independent proof.
func (e *engine) presentationReceipt(ctx context.Context, w io.Writer, diagnostic string) error {
	var steps int
	if n, err := fmt.Sscanf(diagnostic, "WebKit native checks passed = %d", &steps); err != nil || n != 1 ||
		steps < 31 || diagnostic != fmt.Sprintf("WebKit native checks passed = %d\n", steps) {
		return domain.ErrDenied
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.busy != "" || e.j.audit() != nil {
		return domain.ErrCorrupt
	}
	tx, err := e.j.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	all, err := e.j.heads(tx)
	if err != nil || len(all) != 1 {
		return domain.ErrCorrupt
	}
	t := all[0]
	c := &change{j: e.j, tx: tx}
	if t.Stage != stopped || t.Profile != e.j.profile || t.Problem != "" || !t.Launch.Closed ||
		!loopback(t.Launch.Address) || len(t.Launch.Checks) != 3 || c.validArchive(t) != nil ||
		!t.Image.bound(t) || !t.Service.bound(t) || c.verifyRelease(t) != nil || e.j.decision(tx, t, t.Release, staged) != nil {
		return domain.ErrCorrupt
	}
	events, err := e.j.history(tx, t.ID)
	if err != nil || len(events) == 0 || len(events) != t.Version || events[len(events)-1].Action != "rollback_checked" {
		return domain.ErrCorrupt
	}
	for i, check := range t.Launch.Checks {
		if check.Request != t.Doc.Checks[i].Request || check.Code != t.Doc.Checks[i].Code ||
			check.Elapsed < 0 || !domain.Digest(check.Digest) {
			return domain.ErrCorrupt
		}
	}
	plan, err := delivery(t, e.j.hosted)
	if err != nil {
		return err
	}
	var hooks int
	if o := t.Doc.Origin; o != nil {
		source, err := e.j.source(tx, o.Provider, t.Updated)
		if err != nil || o.Mode != "synthetic" || o.Provider != "github" || o.External != "21" || source.Ticket != t.ID || source.Hooks != 1 ||
			source.current(o, t.Doc.Draft, t.Updated) != nil {
			return domain.ErrCorrupt
		}
		hooks = source.Hooks
	}
	if e.j.hosted != nil && (plan.Check == nil || plan.Service == nil || hooks != 1) {
		return domain.ErrCorrupt
	}
	return json.NewEncoder(w).Encode(map[string]any{
		"origin": t.Doc.Origin, "unique_hooks": hooks,
		"delivery": plan,
		"profile":  Profile, "synthetic": true, "native_checks": steps, "platform": t.Profile.Platform, "controller": t.Profile.Operator,
		"shell": ShellHash, "toolchain": t.Profile.Toolchain, "id": t.ID, "revision": t.Revision,
		"manifest": t.Doc.Manifest, "approval_subject": t.Approval.Subject, "candidate": t.Candidate.Head,
		"build": t.Build, "qa": t.QA, "binary": t.Binary, "package": t.Package, "release_subject": t.Release.Subject,
		"validation_image": t.Image, "service_image": t.Service,
		"checks": t.Launch.Checks, "events": len(events), "event_head": events[len(events)-1].Hash,
		"usage": usage(), "stage": t.Stage, "destination": "loopback", "cloud_release": false,
	})
}
