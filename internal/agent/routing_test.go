package agent

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/obahamondev/Minka/internal/domain"
)

type startupTranscript struct {
	io.Reader
	io.Writer
}

func (startupTranscript) Close() error { return nil }

// Synthetic protocol transcripts, without a CLI, model, account or actual turn.
func TestPortableRoutingHandshake(t *testing.T) {
	const ready = `{"method":"account/updated","params":{"authMode":"chatgpt","reason":"workspaceRoutingReady"}}`
	const account = `{"id":10,"result":{"account":{"type":"chatgpt","email":"private@example.invalid"},"requiresOpenaiAuth":true,"userId":"private-user","workspaceRouting":{"chatgptAccountId":"private-workspace"}}}`
	const policy = `{"id":18,"result":{"requirements":null}}`
	const model = `{"id":11,"result":{"data":[{"model":"sample","supportedReasoningEfforts":[{"reasoningEffort":"low"}]}]}}`
	const limits = `{"id":15,"result":{"accountId":"private-workspace","ordinaryUsageAllowed":true,"rateLimits":{}}}`
	again := strings.Replace(account, `"id":10`, `"id":19`, 1)
	late := []string{account, ready, model, limits, policy, again, strings.Replace(model, ":11,", ":31,", 1), strings.Replace(limits, ":15,", ":35,", 1)}
	for _, tt := range []struct {
		name, reason string
		replies      []string
	}{
		{"same-owner", "", []string{ready, account, policy, again, model, limits}},
		{"during-catalog", "", late},
		{"managed", "managed_policy", []string{ready, account, strings.Replace(policy, "null", `{"allowLocal":false}`, 1)}},
		{"changed-user", "identity_changed", []string{ready, account, policy, strings.Replace(again, "private-user", "new-user", 1)}},
		{"changed-workspace", "identity_changed", []string{ready, account, policy, strings.Replace(again, "private-workspace", "new-workspace", 1)}},
		{"unknown-owner", "account_changed", []string{strings.Replace(ready, `"workspaceRoutingReady"`, "null", 1)}},
		{"repeated", "unexpected_routing_update", []string{ready, account, ready}},
		{"external", "account_changed", []string{strings.Replace(ready, "chatgpt", "chatgptAuthTokens", 1)}},
		{"signed-out", "signed_out", []string{`{"id":10,"result":{"requiresOpenaiAuth":true,"account":null}}`}},
		{"rpc-incompatible", "account_rpc_incompatible", []string{`{"id":10,"error":{"code":-32602,"message":"private-detail"}}`}},
		{"rpc-rejected", "account_request_rejected", []string{`{"id":10,"error":{"code":-32600,"message":"private-detail"}}`}},
		{"rpc-other", "server_error", []string{`{"id":10,"error":{"code":-32030,"message":"private-detail"}}`}},
		{"no-route", "missing_routing_owner", []string{ready, account, policy, strings.Replace(again, `"workspaceRouting":{"chatgptAccountId":"private-workspace"}`, `"workspaceRouting":null`, 1)}},
		{"rpc-error", "account_routing_error", []string{`{"id":10,"error":{"code":-32603,"message":"private-detail"}}`}},
		{"missing-field", "account_schema", []string{`{"id":10,"result":{"account":{"type":"chatgpt"}}}`}},
		{"api-key", "not_chatgpt", []string{strings.Replace(account, "chatgpt", "apiKey", 1)}},
		{"unrelated-usage", "usage_owner_mismatch", []string{account, model, strings.Replace(limits, "private-workspace", "other", 1)}},
		{"unknown-allowance", "allowance_unknown", []string{ready, account, policy, again, model, strings.Replace(limits, "true", "null", 1)}},
		{"denied-allowance", "allowance_denied", []string{ready, account, policy, again, model, strings.Replace(limits, "true", "false", 1)}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var sent bytes.Buffer
			all := append([]string{`{"id":1,"result":{"userAgent":"example"}}`}, tt.replies...)
			wire := startupTranscript{strings.NewReader(strings.Join(all, "\n")), &sent}
			_, p, err := ScopedTurn(t.Context(), wire, ScopedCall{Directory: "/work", Salt: domain.Key("salt"), Probe: true, Catalog: true, Request: Request{Scope: Scope{Effort: "low"}}})
			if (err == nil) != (tt.reason == "") || p.Blocked != tt.reason || p.IncludedUsage != (err == nil) {
				t.Fatalf("unexpected %s at %s (%v)", p.Blocked, p.Step, err)
			}
			data, e := json.Marshal(p)
			if e != nil || bytes.Contains(data, []byte("private")) || strings.Contains(sent.String(), "thread/") || strings.Contains(sent.String(), "turn/") {
				t.Fatal("inventory crossed disclosure or authority boundary")
			}
			if err == nil {
				if !p.RoutingReady || !p.RoutingRechecked || !p.RequirementsChecked || len(p.Models) != 1 || !p.ChatGPT || p.AccountBinding != "" {
					t.Fatal("incomplete routing check")
				}
				r := sent.String()
				if !strings.Contains(r, `{"method":"initialized"}`) || strings.Count(r, `"refreshToken":false`) != 2 || !strings.Contains(r, `{"id":18,"method":"configRequirements/read"}`) || strings.Contains(r, `"refreshToken":true`) {
					t.Fatal("incorrect re-read contract")
				}
			}
		})
	}
}
func TestRoutingOutsidePortableAdmission(t *testing.T) {
	m := frame{Method: "account/updated", Params: json.RawMessage(`{"authMode":"chatgpt","reason":"workspaceRoutingReady"}`)}
	for _, p := range []*ScopedReport{nil, {Preflight: Preflight{Initialized: true}, Step: "thread/start"}, {Preflight: Preflight{Initialized: true}, Step: "turn/stream"}} {
		w := wire{portable: p}
		if !errors.Is(w.accountUpdate(m), domain.ErrDenied) {
			t.Fatal("update accepted outside portable admission")
		}
	}
}
