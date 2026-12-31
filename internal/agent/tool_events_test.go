package agent

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
)

func toolItem(method, item string) frame {
	return frame{Method: "item/" + method, Params: json.RawMessage(`{"threadId":"thread-1","turnId":"turn-1","item":` + item + `}`)}
}

func toolTrace(t *testing.T, input ...frame) (*wire, []string, error) {
	t.Helper()
	w := &wire{frames: make(chan frame, len(input)+2), idle: time.Second, progress: time.Now(), request: request()}
	w.result.Session = Session{Thread: "thread-1", Turn: "turn-1"}
	var observed []string
	w.request.Observe = func(e Event) { observed = append(observed, e.Kind) }
	for _, m := range input {
		w.frames <- m
	}
	w.frames <- toolItem("completed", `{"type":"agentMessage","id":"a","text":"{\"ok\":true}"}`)
	w.frames <- frame{Method: "turn/completed", Params: json.RawMessage(`{"threadId":"thread-1","turn":{"id":"turn-1","status":"completed"}}`)}
	close(w.frames)
	err := w.stream(t.Context())
	return w, observed, err
}

func TestToolDeliveryIsIdempotent(t *testing.T) {
	const start = `{"id":"a-1","type":"commandExecution","command":"synthetic-only","arguments":{"value":9007199254740993}}`
	a := toolItem("started", start)
	same := toolItem("started", `{ "type":"commandExecution", "id":"a-1", "arguments":{"value":9007199254740993}, "command":"synthetic-only" }`)
	done := toolItem("completed", `{"id":"a-1","type":"commandExecution","status":"declined"}`)
	used := frame{Method: "thread/tokenUsage/updated", Params: json.RawMessage(`{"threadId":"thread-1","turnId":"turn-1","tokenUsage":{"total":{"totalTokens":7}}}`)}
	w, events, err := toolTrace(t, a, same, used, done, used, done, a)
	if err != nil || w.meter.ToolRequests != 1 || w.meter.ToolResults != 1 || w.result.Tokens == nil ||
		*w.result.Tokens != 7 || !reflect.DeepEqual(events, []string{"tool_request", "usage", "tool_result", "item", "completed"}) {
		t.Fatal(err, events)
	}
	data, err := json.Marshal(w.meter)
	if err != nil || strings.Contains(string(data), "synthetic-only") || strings.Contains(string(data), "a-1") {
		t.Fatal("item data leaked")
	}
	for name, seq := range map[string][]frame{
		"missing ID":              {toolItem("started", `{"type":"fileChange"}`)},
		"duplicate key":           {toolItem("started", `{"type":"fileChange","id":"safe","ID":"other"}`)},
		"foreign turn":            {{Method: a.Method, Params: json.RawMessage(strings.Replace(string(a.Params), "turn-1", "turn-2", 1))}},
		"foreign thread":          {{Method: a.Method, Params: json.RawMessage(strings.Replace(string(a.Params), "thread-1", "thread-2", 1))}},
		"result first":            {done},
		"changed status":          {a, done, toolItem("completed", `{"id":"a-1","type":"commandExecution","status":"completed"}`)},
		"changed argument":        {a, toolItem("started", strings.Replace(start, "9007199254740993", "9007199254740992", 1))},
		"changed type":            {a, toolItem("completed", `{"id":"a-1","type":"fileChange"}`)},
		"reused as final message": {a, toolItem("completed", `{"id":"a-1","type":"agentMessage"}`)},
	} {
		t.Run(name, func(t *testing.T) {
			w, _, err := toolTrace(t, seq...)
			if !errors.Is(err, ErrProtocol) || len(w.result.Output) != 0 {
				t.Fatal("accepted ambiguous tool delivery", err)
			}
		})
	}
}

func TestToolEventsHaveNoExecutionAuthority(t *testing.T) {
	for _, kind := range []string{"commandExecution", "fileChange", "mcpToolCall", "dynamicToolCall", "collabToolCall", "webSearch", "imageView"} {
		item := `{"id":"one","type":"` + kind + `"}`
		start := toolItem("started", item)
		end := toolItem("completed", item)
		if allowedScopedEvent(start) || allowedScopedEvent(end) {
			t.Fatal("tool admitted by portable policy", kind)
		}
		w, _, err := toolTrace(t, start, start, end, end)
		if err != nil || w.meter.ToolResults != 1 || w.meter.ToolRequests != 1 {
			t.Fatal(kind, err)
		}
	}
	// Even a repeat of an event with a JSON-RPC request ID requires denial.
	m := toolItem("started", `{"type":"fileChange","id":"tool-one"}`)
	rpc := m
	rpc.ID = json.RawMessage("2")
	w, _, err := toolTrace(t, m, rpc)
	if !errors.Is(err, domain.ErrDenied) || w.meter.ToolRequests != 1 {
		t.Fatal("request classified as replay")
	}
}

func TestToolReplayDoesNotResetIdle(t *testing.T) {
	original := toolItem("started", `{"id":"first","type":"fileChange"}`)
	var n notification
	if json.Unmarshal(original.Params, &n) != nil {
		t.Fatal("input")
	}
	ids := make(toolEvents)
	if kind, e := ids.accept(original, n); kind != "tool_request" || e != nil {
		t.Fatal(kind, e)
	}
	for len(ids) < toolItemLimit {
		ids[domain.Key("dummy", len(ids))] = toolObservation{}
	}
	if kind, e := ids.accept(original, n); kind != "" || e != nil {
		t.Fatal("replayed tool may not advance progress")
	}
	another := toolItem("started", `{"id":"next","type":"fileChange"}`)
	if json.Unmarshal(another.Params, &n) != nil {
		t.Fatal("input")
	}
	if _, e := ids.accept(another, n); !errors.Is(e, ErrProtocol) || len(ids) != toolItemLimit {
		t.Fatal("missing turn bound")
	}
}
