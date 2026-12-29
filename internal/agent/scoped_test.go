package agent

import (
	"encoding/json"
	"github.com/obahamondev/Minka/internal/domain"
	"net"
	"testing"
	"time"
)

// Synthetic wire assertions only. No account, sandbox or real inference.
func TestScopedNegotiation(t *testing.T) {
	for _, scenario := range []string{"catalog", "catalog-quota", "probe", "turn", "misbound", "profile", "mcp", "quota", "tool", "root", "network"} {
		t.Run(scenario, func(t *testing.T) {
			a, b := net.Pipe()
			defer b.Close()
			b.SetDeadline(time.Now().Add(3 * time.Second))
			done := make(chan bool, 1)
			go func() {
				defer b.Close()
				sent := false
				defer func() { done <- sent }()
				in, out := json.NewDecoder(b), json.NewEncoder(b)
				for {
					var m struct {
						ID     int
						Method string
						Params fields
					}
					if in.Decode(&m) != nil {
						return
					}
					v := fields{}
					switch m.Method {
					case "initialize":
						v["userAgent"] = "fixture"
					case "initialized":
						continue
					case "account/read":
						if m.Params["refreshToken"] != false {
							return
						}
						v = fields{"requiresOpenaiAuth": true, "userId": "actor", "account": fields{"type": "chatgpt"}}
					case "model/list":
						v = fields{"data": []fields{{"model": "example", "supportedReasoningEfforts": []fields{{"reasoningEffort": "low"}}}}}
					case "account/rateLimits/read":
						v = fields{"rateLimits": fields{}, "ordinaryUsageAllowed": scenario != "quota" && scenario != "catalog-quota"}
					case "permissionProfile/list":
						if scenario == "catalog" {
							t.Error("inventory must end before profile or thread creation")
							return
						}
						v = fields{"data": []fields{{"id": PilotProfile, "allowed": scenario != "profile"}}}
					case "mcpServerStatus/list":
						v["data"] = []any{}
						if scenario == "mcp" {
							v["data"] = []any{fields{}}
						}
					case "thread/start":
						if m.Params["permissions"] != PilotProfile || m.Params["sandbox"] != nil || m.Params["ephemeral"] != true || !emptyEnvs(m.Params) {
							return
						}
						v = fields{"thread": fields{"id": "independent"}, "model": "example", "modelProvider": "openai", "cwd": "/work", "runtimeWorkspaceRoots": []string{"/work"}, "approvalPolicy": "on-request", "approvalsReviewer": "user", "activePermissionProfile": fields{"id": PilotProfile}, "sandbox": fields{"type": "readOnly", "networkAccess": scenario == "network"}}
						if scenario == "root" {
							v["runtimeWorkspaceRoots"] = []string{"/work", "/other"}
						}
					case "turn/start":
						sent = true
						if !emptyEnvs(m.Params) || m.Params["sandboxPolicy"] != nil {
							return
						}
						v = fields{"turn": fields{"id": "once", "status": "inProgress"}}
					case "turn/interrupt":
						return
					default:
						return
					}
					if out.Encode(fields{"id": m.ID, "result": v}) != nil {
						return
					}
					if m.Method == "turn/start" {
						if scenario == "tool" {
							out.Encode(fields{"method": "item/started", "params": fields{"item": fields{"type": "commandExecution"}}})
							continue
						}
						out.Encode(fields{"method": "thread/tokenUsage/updated", "params": fields{"threadId": "independent", "turnId": "once", "tokenUsage": fields{"total": fields{"totalTokens": 19}}}})
						out.Encode(fields{"method": "item/completed", "params": fields{"threadId": "independent", "turnId": "once", "item": fields{"type": "agentMessage", "text": `{"OK":true}`}}})
						out.Encode(fields{"method": "turn/completed", "params": fields{"threadId": "independent", "turn": fields{"id": "once", "status": "completed"}}})
					}
				}
			}()
			r := request()
			r.Scope.Role = "spec"
			r.Scope.Effort = "low"
			limit := int64(100)
			r.MaxTokens = &limit
			salt := domain.Key("salt")
			binding := domain.Key("minka.portable.account.v1", salt, "actor", "")
			if scenario == "misbound" {
				binding = domain.Key("someone-else")
			}
			inventory := scenario == "catalog" || scenario == "catalog-quota"
			if inventory {
				r = Request{Scope: Scope{Effort: "low"}}
				binding = ""
			}
			result, report, err := ScopedTurn(t.Context(), a, ScopedCall{Directory: "/work", Salt: salt, Binding: binding, Request: r, Probe: scenario == "probe" || inventory, Catalog: inventory})
			if scenario == "catalog" && (report.Step != "catalog-only" || len(report.Models) != 1 || report.Models[0] != "example" || report.RestrictedThread || report.ModelAndEffort || !report.IncludedUsage || report.AccountBinding != "") {
				t.Fatal("inventory acquired authority")
			}
			sent := <-done
			if sent != (scenario == "turn" || scenario == "tool") || (err == nil) != (scenario == "turn" || scenario == "probe" || scenario == "catalog") {
				t.Fatal(scenario, sent, report.Step, err)
			}
			if scenario == "turn" && (result.Tokens == nil || *result.Tokens != 19 || !report.IncludedUsage) {
				t.Fatal("missing meter")
			}
		})
	}
}
func emptyEnvs(p fields) bool { v, ok := p["environments"].([]any); return ok && len(v) == 0 }
