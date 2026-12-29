package console

import (
	"testing"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/store"
)

func TestMeterRequiresLatestScopedCursor(t *testing.T) {
	a := setup(t)
	owner, reader := a.person("operator", true), a.person("reader", false)
	w, p, base := owner.project()
	old := owner.call(200, base+"/snapshot", nil)["cursor"].(string)
	cfg, d, _ := example(t)
	owner.publish(base, cfg, d)
	cursor := owner.call(200, base+"/snapshot", nil)["cursor"].(string)
	path := base + "/metrics?at=" + cursor
	reader.call(404, path, nil)
	owner.call(400, base+"/metrics", nil)
	owner.call(400, path+"&at="+cursor, nil)
	owner.call(400, path+"&workspace="+w, nil)
	owner.call(410, base+"/metrics?at="+old, nil)
	owner.grant(w, p, "viewer", 0, reader)
	cursor = reader.call(200, base+"/snapshot", nil)["cursor"].(string)
	path = base + "/metrics?at=" + cursor
	page := reader.call(200, path, nil)
	rows := page["tickets"].([]any)
	if len(rows) != 1 || page["cursor"] != cursor || page["format"] != "minka.project.metrics.v1" || page["observed_at"] == nil {
		t.Fatal("missing measured scope")
	}
	row := rows[0].(object)
	m := row["measurement"].(object)
	u := row["usage"].(object)
	if m["scope"] != "current_revision" || m["revision"] != row["revision"] || m["state_seconds"].(object)["queued"] == nil || m["delivery"].(object)["closed_at"] != nil ||
		m["remaining_tokens"] != nil || m["remaining_cloud_usd_micros"] != nil || m["remaining_turns"] != float64(cfg.MaxTurns) ||
		u["scope"] != "ticket_all_revisions" || u["tokens"] != nil || u["settled_usd_micros"] != nil || u["reserved_usd_micros"] != float64(0) {
		t.Fatal("confused reservation, unknown charges or scope")
	}
	owner.grant(w, p, "remove", 1, reader)
	reader.call(404, path, nil)
}

func TestDeliveryRequiresVerificationAndClosure(t *testing.T) {
	tkt := Ticket{Created: 90}
	r := &store.Run{State: "done", Created: 100, Records: map[string]store.Record{
		"production":        {State: "succeeded", Output: domain.Key("deployment")},
		"verify_production": {State: "succeeded", Output: domain.Key("verification"), Epoch: 4},
	}}
	r.Workflow.Mode = "production"
	r.Profile.Target = "reviewed"
	o := store.Observation{Run: r, Events: []store.Event{
		{State: "queued", Time: 100},
		{State: "running", Time: 112},
		{State: "prod_verified", Node: "verify_production", Event: "ok", Time: 118, Epoch: 4},
		{State: "done", Node: "verify_production", Event: "tracker_synced", Time: 122},
		{State: "done", Event: "usage_recorded", Time: 126},
	}}
	d := delivery(tkt, o, 130)
	if d.ClosedAt == nil || *d.ClosedAt != 122 || d.CycleSeconds == nil || *d.CycleSeconds != 10 || d.LeadSeconds == nil || *d.LeadSeconds != 32 {
		t.Fatal("measured wrong delivery window")
	}
	none := func() {
		t.Helper()
		if delivery(tkt, o, 130) != (deliveryWindow{}) {
			t.Fatal("unverified delivery")
		}
	}
	r.Profile.Target = "inbox"
	none()
	r.Profile.Target = "reviewed"
	r.Workflow.Mode = "fixture"
	none()
	r.Workflow.Mode = "production"
	o.Events[2].Epoch = 2
	none()
	o.Events[2].Epoch = 4
	o.Events[3].Time = 107
	none()
	o.Events[3].Time = 122
	o.Events[3].Event = "audit"
	none()
	o.Events[3].Event = "tracker_synced"
	delete(r.Records, "production")
	none()
}
