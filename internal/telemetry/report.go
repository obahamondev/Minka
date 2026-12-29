package telemetry

import (
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/store"
	"time"
)

type Timing struct {
	ProcessingSeconds, WaitingSeconds    int64
	Attempts, Failures, Retries, Expired int
}
type TicketReport struct {
	TicketBudget                                                                           store.TicketBudget
	Run, Mode, State                                                                       string
	LeadSeconds, ProcessingSeconds, WaitingSeconds, QueueSeconds, PausedSeconds            int64
	Stages                                                                                 map[string]*Timing
	Grants, Denials, ChangesRequested, Reworks, TurnReservations, ObservedTurns, Rollbacks int
	KnownTokens                                                                            *int64
	SettledCostMicros                                                                      *int64
	HeldCostMicros                                                                         int64
	UnsettledOperations                                                                    int64
	ProviderQuotaStopped                                                                   bool
	History                                                                                []store.Attempt
}

// Report derives time from transitions, not from agent messages. Time after
// terminal states is excluded. Costs without settlement and partial token
// observations are deliberately nullable.
func Report(r *store.Run, events []store.Event, history []store.Attempt, audit store.Audit, now time.Time) (TicketReport, error) {
	var result TicketReport
	if r == nil || len(events) == 0 || len(history) != int(r.Epoch) || audit.Run != r.ID || audit.Version != r.Version || int64(len(events)) != r.Version || events[len(events)-1].State != r.State {
		return result, domain.ErrStale
	}
	result = TicketReport{Run: r.ID, Mode: r.Workflow.Mode, State: r.State, History: history, Stages: map[string]*Timing{}, Reworks: r.Usage.Rework, TurnReservations: r.Usage.Turns, HeldCostMicros: r.Usage.ReservedMicros, UnsettledOperations: audit.UnsettledCosts, ProviderQuotaStopped: r.Usage.QuotaStopped}
	if audit.SettledCosts > 0 {
		result.SettledCostMicros = &r.Usage.SpentMicros
	}
	if !r.Usage.Unknown {
		result.KnownTokens = r.Usage.Tokens
	}
	end := now.Unix()
	if r.Terminal() {
		end = events[len(events)-1].Time
	}
	if end < r.Created || events[0].Time != r.Created {
		return TicketReport{}, domain.ErrCorrupt
	}
	result.LeadSeconds = end - r.Created
	stage := func(node string) *Timing {
		if result.Stages[node] == nil {
			result.Stages[node] = &Timing{}
		}
		return result.Stages[node]
	}
	for _, a := range history {
		part := stage(a.Node)
		part.Attempts++
		if a.TurnObserved {
			result.ObservedTurns++
		}
		switch a.State {
		case "expired":
			part.Expired++
		case "failed", "blocked", "incident", "reconcile":
			part.Failures++
		case "retry":
			part.Retries++
		}
	}
	for i, ev := range events {
		until := end
		if i+1 < len(events) {
			until = events[i+1].Time
		}
		if ev.Version != int64(i+1) || until < ev.Time || ev.Time < r.Created || ev.Epoch < 0 || ev.Epoch > r.Epoch {
			return TicketReport{}, domain.ErrCorrupt
		}
		duration := until - ev.Time
		switch ev.State {
		case "running":
			if ev.Epoch == 0 {
				return TicketReport{}, domain.ErrCorrupt
			}
			stage(history[ev.Epoch-1].Node).ProcessingSeconds += duration
			result.ProcessingSeconds += duration
		case "waiting":
			stage(ev.Node).WaitingSeconds += duration
			result.WaitingSeconds += duration
		case "queued":
			result.QueueSeconds += duration
		case "blocked", "reconcile":
			result.PausedSeconds += duration
		}
		switch ev.Event {
		case "approved":
			result.Grants++
		case "changes_requested":
			result.ChangesRequested++
		case "denied":
			result.Denials++
		}
		if ev.State == "rolled_back" && (i == 0 || events[i-1].State != "rolled_back") {
			result.Rollbacks++
		}
	}
	return result, nil
}
