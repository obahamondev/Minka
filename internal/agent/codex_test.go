package agent

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/obahamondev/Minka/internal/domain"
	"io"
	"net"
	"testing"
	"time"
)

type peer struct{ scenario string }

func (p peer) Open(ctx context.Context, _ Scope) (io.ReadWriteCloser, error) {
	client, server := net.Pipe()
	go func() {
		defer server.Close()
		in := bufio.NewScanner(server)
		for in.Scan() {
			var f frame
			if json.Unmarshal(in.Bytes(), &f) != nil {
				return
			}
			switch f.Method {
			case "initialize":
				fmt.Fprintln(server, `{"id":1,"result":{"userAgent":"stub"}}`)
			case "account/read":
				fmt.Fprintln(server, `{"id":10,"result":{"requiresOpenaiAuth":true,"account":{"type":"chatgpt"}}}`)
			case "model/list":
				fmt.Fprintln(server, `{"id":11,"result":{"data":[{"model":"example","supportedReasoningEfforts":[{"reasoningEffort":"medium"}]}]}}`)
			case "account/rateLimits/read":
				fmt.Fprintln(server, `{"id":15,"result":{"ordinaryUsageAllowed":true,"rateLimits":{}}}`)
			case "thread/start", "thread/resume":
				network := p.scenario == "unsafe"
				fmt.Fprintf(server, `{"id":2,"result":{"thread":{"id":"thread-1"},"model":"example","modelProvider":"openai","cwd":"/work","approvalPolicy":"on-request","sandbox":{"type":"readOnly","networkAccess":%t}}}`+"\n", network)
			case "turn/start":
				fmt.Fprint(server, `{"id":3,"result":{"turn":`)
				fmt.Fprintln(server, `{"id":"turn-1"}}}`)
				switch p.scenario {
				case "stream", "noise":
					method := "item/agentMessage/delta"
					if p.scenario == "noise" {
						method = "unknown/heartbeat"
					}
					for range 50 {
						if _, e := fmt.Fprintf(server, `{"method":"%s","params":{"threadId":"thread-1","turnId":"turn-1","delta":"ok"}}`+"\n", method); e != nil {
							return
						}
						time.Sleep(6 * time.Millisecond)
					}
					continue
				case "metrics":
					fmt.Fprintln(server, `{"method":"account/rateLimits/updated","params":{"rateLimits":{"primary":{"usedPercent":35}}}}`)
					fmt.Fprintln(server, `{"method":"item/started","params":{"threadId":"thread-1","turnId":"turn-1","item":{"type":"commandExecution","id":"cmd-1"}}}`)
					fmt.Fprintln(server, `{"method":"item/completed","params":{"threadId":"thread-1","turnId":"turn-1","item":{"type":"commandExecution","id":"cmd-1"}}}`)
				case "reroute":
					fmt.Fprintln(server, `{"method":"model/rerouted","params":{}}`)
					continue
				case "idle":
					continue
				case "wrong":
					fmt.Fprintln(server, `{"method":"turn/completed","params":{"threadId":"thread-1","turn":{"id":"other","status":"completed"}}}`)
					continue
				case "approval":
					fmt.Fprintln(server, `{"method":"item/commandExecution/requestApproval","id":9,"params":{}}`)
					continue
				case "quota":
					fmt.Fprintln(server, `{"method":"account/rateLimits/updated","params":{"rateLimits":{"primary":{"usedPercent":100}}}}`)
					continue
				case "eof":
					return
				case "malformed":
					fmt.Fprintln(server, "{")
					continue
				case "failed":
					fmt.Fprintln(server, `{"method":"turn/completed","params":{"threadId":"thread-1","turn":{"id":"turn-1","status":"failed"}}}`)
					continue
				}
				fmt.Fprintln(server, `{"method":"thread/tokenUsage/updated","params":{"threadId":"thread-1","turnId":"turn-1","tokenUsage":{"total":{"totalTokens":17,"inputTokens":10,"cachedInputTokens":4,"outputTokens":7,"reasoningOutputTokens":2}}}}`)
				fmt.Fprintln(server, `{"method":"item/completed","params":{"threadId":"thread-1","turnId":"turn-1","item":{"type":"agentMessage","text":"{\"ok\":true}"}}}`)
				fmt.Fprintln(server, `{"method":"turn/completed","params":{"threadId":"thread-1","turn":{"id":"turn-1","status":"completed"}}}`)
			case "turn/interrupt":
				return
			}
		}
	}()
	return client, nil
}
func request() Request {
	return Request{Scope: Scope{domain.Key("run"), "triage", domain.Key("in"), "work", "trial", domain.Key("policy"), "example", "medium", 1}, Deadline: time.Now().Add(2 * time.Second), Idle: 100 * time.Millisecond, Prompt: "Classify this fixture.", Schema: json.RawMessage(`{"type":"object"}`), Validate: func(b []byte) error {
		var v struct{ OK bool }
		if domain.Strict(b, &v) != nil || !v.OK {
			return ErrProtocol
		}
		return nil
	}}
}
func TestProtocol(t *testing.T) {
	for scenario, want := range map[string]error{"ok": nil, "idle": ErrIdle, "approval": ErrApproval, "quota": ErrQuota, "unsafe": domain.ErrDenied, "failed": ErrFailed, "wrong": ErrProtocol, "eof": domain.ErrUnknown, "malformed": domain.ErrUnknown} {
		t.Run(scenario, func(t *testing.T) {
			r, e := (Codex{peer{scenario}}).Run(t.Context(), request())
			if !errors.Is(e, want) {
				t.Fatal(e)
			}
			if e == nil && (r.Tokens == nil || *r.Tokens != 17) {
				t.Fatal("usage")
			}
		})
	}
}
func TestRuntimeBounds(t *testing.T) {
	for _, test := range []struct {
		name string
		want error
	}{
		{"metrics", nil}, {"capped", domain.ErrBudget}, {"reroute", domain.ErrDenied}, {"noise", ErrIdle}, {"stream", context.DeadlineExceeded},
	} {
		t.Run(test.name, func(t *testing.T) {
			req := request()
			switch test.name {
			case "stream":
				req.Deadline = time.Now().Add(100 * time.Millisecond)
				req.Idle = time.Second
			case "noise":
				req.Idle = 100 * time.Millisecond
			case "capped":
				cap := int64(16)
				req.MaxTokens = &cap
			}
			res, e := (Codex{peer{test.name}}).Run(t.Context(), req)
			if !errors.Is(e, test.want) {
				t.Fatal(e)
			}
			m := res.Session.Metrics
			if test.name == "metrics" && (m == nil || m.PrimaryPercent == nil || *m.PrimaryPercent != 35 || m.Cumulative == nil || m.Cumulative.CachedInputTokens == nil || *m.Cumulative.CachedInputTokens != 4 || m.ToolRequests != 1 || m.ToolResults != 1) {
				t.Fatal(m)
			}
			if test.name == "noise" && (m == nil || m.UnknownEvents == 0) {
				t.Fatal(m)
			}
		})
	}
}

func TestResumeBinding(t *testing.T) {
	r := request()
	count := int64(10)
	r.Resume = &Session{Scope: r.Scope, Provider: "codex", Thread: "thread-1", Turn: "old", Total: &count}
	c := Codex{peer{"ok"}}
	out, e := c.Run(t.Context(), r)
	if e != nil || out.Tokens == nil || *out.Tokens != 7 {
		t.Fatal(e)
	}
	r.Scope.Epoch++
	if _, e = c.Run(t.Context(), r); !errors.Is(e, domain.ErrStale) {
		t.Fatal(e)
	}
}
