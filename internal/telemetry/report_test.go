package telemetry

import (
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/store"
	"testing"
	"time"
)

func TestTicketTimingAndUnknownCost(t *testing.T) {
	r := &store.Run{ID: domain.Key("ledger"), State: "failed", Created: 10, Version: 5, Epoch: 2, Usage: domain.Usage{Turns: 2, Unknown: true, ReservedMicros: 300}}
	events := []store.Event{
		{Version: 1, Time: 10, State: "queued"},
		{Version: 2, Epoch: 1, Time: 11, State: "running", Event: "claimed"},
		{Version: 3, Epoch: 1, Time: 14, State: "waiting", Node: "ci"},
		{Version: 4, Epoch: 2, Time: 34, State: "running", Event: "claimed"},
		{Version: 5, Epoch: 2, Time: 35, State: "failed"},
	}
	history := []store.Attempt{{Node: "triage", State: "expired"}, {Node: "implement", State: "failed", TurnObserved: true}}
	audit := store.Audit{Run: r.ID, Version: r.Version, UnsettledCosts: 1}
	v, e := Report(r, events, history, audit, time.Unix(100, 0))
	if e != nil || v.LeadSeconds != 25 || v.QueueSeconds != 1 || v.WaitingSeconds != 20 || v.ProcessingSeconds != 4 || v.SettledCostMicros != nil || v.KnownTokens != nil || v.HeldCostMicros != 300 || v.ObservedTurns != 1 || v.TurnReservations != 2 || v.Stages["ci"].WaitingSeconds != 20 || v.Stages["triage"].Expired != 1 {
		t.Fatal(v, e)
	}
	events[3].Time = 5
	if _, e = Report(r, events, history, audit, time.Now()); e == nil {
		t.Fatal("backward ledger clock")
	}
}
