package store

import (
	"github.com/obahamondev/Minka/internal/domain"
	"testing"
)

func TestUnmeteredStops(t *testing.T) {
	for _, tc := range []struct {
		action, reason, wantState, wantReason string
		quota                                 bool
	}{
		{"ok", "", "blocked", "token_budget", false},
		{"blocked", "agent_approval", "blocked", "agent_approval", false},
		{"blocked", "validation", "blocked", "quota", true},
		{"reconcile", "unknown_effect", "reconcile", "unknown_effect", false},
	} {
		t.Run(tc.wantReason, func(t *testing.T) {
			db := database(t)
			item, w, profile := seed(t)
			cap := int64(50)
			w.Defaults.Budget.Tokens = &cap
			a, e := db.Admit(t.Context(), item, "admission", w, profile)
			if e != nil {
				t.Fatal(e)
			}
			ok(t, db, claim(t, db, a.ID))
			l := claim(t, db, a.ID)
			if e = db.Complete(t.Context(), l, Outcome{Manifest: domain.Key("input"), Action: tc.action, Reason: tc.reason, Quota: tc.quota}); e != nil {
				t.Fatal(e)
			}
			r, e := db.Load(t.Context(), a.ID)
			if e != nil || r.State != tc.wantState || r.Reason != tc.wantReason || !r.Usage.Unknown || r.Active != "" || r.Usage.QuotaStopped != tc.quota {
				t.Fatal(r, e)
			}
		})
	}
}
