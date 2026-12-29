package console

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/obahamondev/Minka/internal/agent"
	"github.com/obahamondev/Minka/internal/store"
)

func TestActivityFromScopedLedger(t *testing.T) {
	a := setup(t)
	owner := a.person("owner", true)
	reader := a.person("reader", false)
	w, p, base := owner.project()
	cfg, d, _ := example(t)
	path := owner.publish(base, cfg, d)
	ticket := owner.call(200, path, nil)
	link := ticket["activity"].(string)
	reader.call(404, link, nil)
	owner.grant(w, p, "viewer", 0, reader)
	view := reader.call(200, link, nil)
	u := view["usage"].(map[string]any)
	if view["run_id"] != ticket["ticket"].(map[string]any)["run_id"] || view["state"] != "queued" || len(view["events"].([]any)) != 1 || len(view["attempts"].([]any)) != 0 || u["source"] != "unknown" || u["tokens"] != nil || u["settled_usd"] != nil || u["estimated_usd"] != nil {
		t.Fatal("unmeasured activity reported")
	}
	reader.call(404, path+"/activity?revision=2", nil)
	owner.grant(w, p, "remove", 1, reader)
	reader.call(404, link, nil)
}

func TestPublicAttemptProjection(t *testing.T) {
	total, in, cached, out, reason := int64(12), int64(9), int64(4), int64(3), int64(2)
	a := store.Attempt{Epoch: 1, Node: "implement", State: "succeeded", TurnObserved: true, Metrics: &agent.Metrics{
		Server: "private-server", Output: "private-output", WallMS: 17, ToolRequests: 2, ToolResults: 2,
		Cumulative: &agent.UsageSnapshot{TotalTokens: &total, InputTokens: &in, CachedInputTokens: &cached, OutputTokens: &out, ReasoningOutputTokens: &reason},
	}}
	view, e := attemptView(a, "codex")
	raw, _ := json.Marshal(view)
	if e != nil || strings.Contains(string(raw), "private") || !strings.Contains(string(raw), `"tokens":12`) || !strings.Contains(string(raw), `"cached_input":4`) || !strings.Contains(string(raw), `"reasoning_output":2`) {
		t.Fatal("unfiltered checkpoint", e)
	}
	cost := int64(123)
	raw, _ = json.Marshal(usageView(store.TicketBudget{SettledCostMicros: &cost}))
	if !strings.Contains(string(raw), `"settled_usd":0.000123`) {
		t.Fatal("cost precision lost")
	}
	events := []store.Event{{State: "queued", Time: 100}, {State: "running", Time: 102}, {State: "waiting", Time: 105}, {State: "running", Time: 112}, {State: "done", Time: 114}}
	v := intervals(events, 180)
	if v["queued"] != 2 || v["waiting"] != 7 || v["running"] != 5 || intervals(events, 101) != nil {
		t.Fatal("bad time attribution")
	}
}
