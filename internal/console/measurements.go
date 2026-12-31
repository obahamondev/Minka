package console

import (
	"net/url"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/store"
)

// Match the project scope and observed snapshot before we query the ledger.
// A cursor is a consistency check only. The normal viewer grant is required.
func measurements(q *request) (any, error) {
	params, err := url.ParseQuery(q.r.URL.RawQuery)
	if err != nil || len(params["at"]) != 1 || len(params["after"]) > 1 || (params.Has("after") && params.Get("after") == "") {
		return nil, domain.ErrInvalid
	}
	for key := range params {
		if key != "at" && key != "after" {
			return nil, domain.ErrInvalid
		}
	}
	return q.readSnapshot(true)
}

type deliveryWindow struct {
	ClosedAt     *int64 `json:"closed_at"`
	LeadSeconds  *int64 `json:"lead_seconds"`
	CycleSeconds *int64 `json:"cycle_seconds"`
}

// A check, model turn, preview, fixture or staging run cannot count as a
// production delivery. Only the recorded production verification followed by
// tracker acknowledgement closes the current revision. Never map a cost or
// a later audit timestamp to the delivery time.
func delivery(t Ticket, obs store.Observation, now int64) deliveryWindow {
	var blank deliveryWindow
	r := obs.Run
	if r == nil || r.State != "done" || r.Workflow.Mode != "production" || r.Profile.Target == "inbox" ||
		t.Created <= 0 || r.Created < t.Created {
		return blank
	}
	for _, n := range []string{"production", "verify_production"} {
		rec := r.Records[n]
		if rec.State != "succeeded" || !domain.Digest(rec.Output) {
			return blank
		}
	}
	var started, verified, closed, last int64
	for _, v := range obs.Events {
		if v.Time < last || v.Time < r.Created || v.Time > now {
			return blank
		}
		last = v.Time
		if v.State == "running" && started == 0 {
			started = v.Time
		}
		if v.Node != "verify_production" {
			continue
		}
		if v.Event == "ok" && v.State == "prod_verified" && v.Epoch == r.Records["verify_production"].Epoch {
			verified = v.Time
		}
		if v.Event == "tracker_synced" && v.State == "done" && verified != 0 && closed == 0 {
			closed = v.Time
		}
	}
	if closed == 0 {
		return blank
	}
	lead := closed - t.Created
	window := deliveryWindow{ClosedAt: &closed, LeadSeconds: &lead}
	if started > 0 && started <= verified && verified <= closed {
		cycle := closed - started
		window.CycleSeconds = &cycle
	}
	return window
}

func measureRun(t Ticket, p Plan, obs store.Observation, now int64) object {
	// The budget already includes superseded revisions and unresolved holds.
	// Expose that single meter only once, on the current ticket. The intervals
	// and delivery observations refer to the current revision alone.
	b := budgetForReview(p.Config, &obs)
	return object{
		"scope": "current_revision", "revision": t.Scope.Revision,
		"state_seconds": intervals(obs.Events, now), "delivery": delivery(t, obs, now),
		"remaining_tokens": b.RemainingTokens, "remaining_turns": b.RemainingTurns,
		"remaining_cloud_usd_micros": b.RemainingCloudMicros, "budget_blockers": b.Blockers,
	}
}
