package store

import (
	"errors"
	"github.com/obahamondev/Minka/internal/domain"
	"testing"
	"time"
)

func waitAtSpec(t *testing.T, s *DB) *Run {
	t.Helper()
	id := admit(t, s)
	for range 3 {
		ok(t, s, claim(t, s, id))
	}
	if l, e := s.Claim(t.Context(), id, time.Minute); l != nil || e != nil {
		t.Fatal(e)
	}
	r, e := s.Load(t.Context(), id)
	if e != nil || r.Wait == nil || !domain.Digest(r.Wait.Evidence) {
		t.Fatal(e)
	}
	return r
}
func TestBoundFeedback(t *testing.T) {
	ctx := t.Context()
	db := database(t)
	r := waitAtSpec(t, db)
	d := Decision{Run: r.ID, Subject: r.Wait.Subject, Actor: "operator", Delivery: "change-1", Changes: domain.Key("Feedback in the trusted issue")}
	for range 2 {
		if e := db.Decide(ctx, d); e != nil {
			t.Fatal(e)
		}
	}
	d.Changes = domain.Key("other feedback")
	if e := db.Decide(ctx, d); !errors.Is(e, domain.ErrConflict) {
		t.Fatal(e)
	}
	d.Allow = true
	d.Changes = ""
	d.Delivery = "late-approval"
	if e := db.Decide(ctx, d); !errors.Is(e, domain.ErrStale) {
		t.Fatal(e)
	}
	if l, e := db.Claim(ctx, r.ID, time.Minute); l != nil || e != nil {
		t.Fatal("superseded gate reused", e)
	}
	current, e := db.Load(ctx, r.ID)
	if e != nil || current.ChangeRequest == "" || current.State != "blocked" || current.Wait != nil || current.Usage.Turns != r.Usage.Turns {
		t.Fatal(e)
	}
	i := r.Item
	i.Revision = "revision-2"
	i.Updated = i.Updated.Add(time.Minute)
	a, e := db.Admit(ctx, i, "new-revision", r.Workflow, r.Profile)
	if e != nil || a.ID == r.ID || a.State != "queued" {
		t.Fatal(e)
	}
	d.Run = a.ID
	if e = db.Decide(ctx, d); !errors.Is(e, domain.ErrStale) {
		t.Fatal(e)
	}
}
func TestRejectChangedEvidence(t *testing.T) {
	db := database(t)
	r := waitAtSpec(t, db)
	n, e := r.Next()
	if e != nil || !r.validGate(n, r.Wait) {
		t.Fatal(e)
	}
	w := *r.Wait
	w.Expires--
	if r.validGate(n, &w) {
		t.Fatal("changed expiration accepted")
	}
	if _, e = db.db.Exec("UPDATE runs SET snapshot=json_set(snapshot,'$.Wait.Evidence',?) WHERE id=?", domain.Key("new"), r.ID); e != nil {
		t.Fatal(e)
	}
	d := Decision{Run: r.ID, Subject: r.Wait.Subject, Actor: "operator", Delivery: "grant", Allow: true}
	if e = db.Decide(t.Context(), d); !errors.Is(e, domain.ErrStale) {
		t.Fatal("old approval accepted", e)
	}
}
func TestTransitiveGate(t *testing.T) {
	s := database(t)
	r := waitAtSpec(t, s)
	r.Wait = nil
	for _, n := range r.Workflow.Nodes {
		if n.ID == "ci_merge_gate" || n.ID == "promotion_gate" {
			before := r.gateEvidence(n)
			if !domain.Digest(before) {
				t.Fatal(n.ID)
			}
			candidate := r.Records["implement"]
			r.Records["implement"] = Record{State: "succeeded", Output: domain.Key("different candidate")}
			if r.gateEvidence(n) == before {
				t.Fatal("candidate change went unnoticed")
			}
			r.Records["implement"] = candidate
		}
		r.Records[n.ID] = Record{State: "succeeded", Output: domain.Key(n.ID)}
	}
}
