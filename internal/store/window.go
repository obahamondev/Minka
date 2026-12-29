package store

import (
	"context"
	"github.com/obahamondev/Minka/internal/domain"
)

// Window identifies a manual approval for an independently inspected merge.
// This is read from the operation's own lease, never accepted from a ticket.
type Window struct {
	Subject         string
	Issued, Expires int64
}

func (s *DB) MergeWindow(ctx context.Context, l Lease) (Window, error) {
	var v Window
	if l.Run == nil || l.Node.ID != "merge" || l.Node.Kind != "broker" {
		return v, domain.ErrDenied
	}
	e := s.write(ctx, func(t *transaction) error {
		r, e := t.check(l.Run.ID, "merge", l.Epoch)
		if e != nil {
			return e
		}
		if r.Workflow.Mode != "preview" && r.Workflow.Mode != "production" || r.Records["merge"].Input != l.Input {
			return domain.ErrDenied
		}
		ok, e := t.granted(r, "merge")
		if e != nil {
			return e
		}
		if !ok {
			return domain.ErrStale
		}
		v.Subject = r.Records["ci_merge_gate"].Output
		if e = t.row("SELECT issued,expires FROM grants WHERE run_id=? AND subject=? AND node='ci_merge_gate' AND actor<>'fixture' AND decision='approved'", r.ID, v.Subject).Scan(&v.Issued, &v.Expires); e != nil {
			return domain.ErrStale
		}
		if v.Issued > t.now || v.Issued < r.Created || v.Expires <= t.now || v.Expires-v.Issued > 900 {
			return domain.ErrStale
		}
		return nil
	})
	if e != nil {
		return Window{}, e
	}
	return v, nil
}
