package agent

import (
	"encoding/json"
	"github.com/obahamondev/Minka/internal/domain"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Synthetic wire assertions only. No account, sandbox or real inference.
func TestScopedNegotiation(t *testing.T) {
	for _, scenario := range []string{"catalog", "catalog-quota", "probe", "turn", "misbound", "profile", "policy", "unconfirmed", "no-ack", "mcp", "no-data", "mcp-cursor", "mcp-rpc", "mcp-bad", "mcp-event", "quota", "tool", "root", "one-root", "null-roots", "no-roots", "cwd", "thread-cwd", "persistent", "network"} {
		t.Run(scenario, func(t *testing.T) {
			dir, e := filepath.EvalSymlinks(t.TempDir())
			if e != nil {
				t.Fatal(e)
			}
			if e = os.Chmod(dir, 0700); e != nil {
				t.Fatal(e)
			}
			pinned, e := os.Open(dir)
			if e != nil {
				t.Fatal(e)
			}
			defer pinned.Close()
			a, b := net.Pipe()
			defer b.Close()
			b.SetDeadline(time.Now().Add(3 * time.Second))
			done := make(chan bool, 1)
			go func() {
				defer b.Close()
				sent, policy, started, listed := false, false, false, false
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
					case "configRequirements/read":
						if m.Params != nil || policy || started {
							t.Error("unexpected requirements request")
							return
						}
						policy = true
						v = fields{"requirements": fields{"allowLocal": scenario != "policy"}}
					case "permissionProfile/list":
						if !policy || scenario == "policy" {
							t.Error("no managed policy check")
							return
						}
						if scenario == "catalog" {
							t.Error("inventory must end before profile or thread creation")
							return
						}
						v = fields{"data": []fields{{"id": PilotProfile, "allowed": scenario != "profile"}}}
					case "mcpServerStatus/list":
						if !started || listed || m.Params["threadId"] != "independent" || m.Params["detail"] != "toolsAndAuthOnly" || m.Params["limit"] != float64(1) || len(m.Params) != 3 || scenario == "unconfirmed" || scenario == "no-ack" {
							t.Error("global, filtered or unconfirmed inventory")
							return
						}
						listed = true
						v["data"] = []any{}
						switch scenario {
						case "mcp":
							v["data"] = []fields{{"name": "private-server", "httpUrl": "https://private.example.invalid"}}
						case "no-data":
							delete(v, "data")
						case "mcp-cursor":
							v["nextCursor"] = "private-cursor"
						case "mcp-rpc":
							out.Encode(fields{"id": m.ID, "error": fields{"code": -32602, "message": "private-response"}})
							continue
						case "mcp-bad":
							v["data"] = true
						case "mcp-event":
							out.Encode(fields{"method": "mcpServer/startupStatus/updated", "params": fields{"name": "private-server"}})
							continue
						}
					case "thread/start":
						tools, ok := m.Params["dynamicTools"].([]any)
						_, roots := m.Params["selectedCapabilityRoots"]
						if !policy || started || listed || m.Params["isolatedDynamicTools"] != true || !ok || len(tools) != 0 || roots || m.Params["developerInstructions"] == nil || m.Params["baseInstructions"] == nil || m.Params["input"] != nil || scenario == "policy" || scenario == "profile" {
							t.Error("thread created without explicit isolation")
							return
						}
						started = true
						rootsRequested, hasRoots := m.Params["runtimeWorkspaceRoots"].([]any)
						if !hasRoots || len(rootsRequested) != 0 || m.Params["cwd"] != dir {
							t.Error("must request zero runtime roots with explicit checkout")
							return
						}
						if m.Params["permissions"] != PilotProfile || m.Params["sandbox"] != nil || m.Params["ephemeral"] != true || !emptyEnvs(m.Params) {
							return
						}
						v = fields{"isolatedDynamicTools": scenario != "unconfirmed", "thread": fields{"id": "independent", "cwd": dir, "ephemeral": true}, "model": "example", "modelProvider": "openai", "cwd": dir, "runtimeWorkspaceRoots": []string{}, "approvalPolicy": "on-request", "approvalsReviewer": "user", "activePermissionProfile": fields{"id": PilotProfile}, "sandbox": fields{"type": "readOnly", "networkAccess": scenario == "network"}}
						if scenario == "no-ack" {
							delete(v, "isolatedDynamicTools")
						}
						switch scenario {
						case "root":
							v["runtimeWorkspaceRoots"] = []string{dir, "/other"}
						case "one-root":
							v["runtimeWorkspaceRoots"] = []string{dir}
						case "no-roots":
							delete(v, "runtimeWorkspaceRoots")
						case "null-roots":
							v["runtimeWorkspaceRoots"] = nil
						case "cwd":
							v["cwd"] = "/other"
						case "thread-cwd":
							v["thread"].(fields)["cwd"] = "/other"
						case "persistent":
							v["thread"].(fields)["ephemeral"] = false
						}
					case "turn/start":
						sent = true
						if !listed || m.Params["threadId"] != "independent" {
							t.Error("turn before scoped inventory")
							return
						}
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
			result, report, err := ScopedTurn(t.Context(), a, ScopedCall{Directory: dir, Checkout: pinned, Salt: salt, Binding: binding, Request: r, Probe: scenario == "probe" || inventory, Catalog: inventory})
			if scenario == "catalog" && (report.Step != "catalog-only" || len(report.Models) != 1 || report.Models[0] != "example" || report.RestrictedThread || report.ModelAndEffort || !report.IncludedUsage || report.AccountBinding != "") {
				t.Fatal("inventory acquired authority")
			}
			sent := <-done
			wantReason := map[string]string{
				"root": "unexpected_runtime_roots", "one-root": "unexpected_runtime_roots", "no-roots": "runtime_roots_unreported", "null-roots": "runtime_roots_unreported",
				"cwd": "cwd_unbound", "thread-cwd": "thread_cwd_unbound", "persistent": "thread_persistent",
				"policy": "managed_policy", "unconfirmed": "isolation_unconfirmed", "no-ack": "isolation_unconfirmed", "mcp": "mcp_registered", "no-data": "mcp_data_missing", "mcp-cursor": "mcp_pagination", "mcp-rpc": "mcp_rpc_error", "mcp-bad": "mcp_response_invalid", "mcp-event": "mcp_inventory_interrupted"}
			if want, ok := wantReason[scenario]; ok && (report.Blocked != want || report.NoMCP || report.RestrictedThread || sent) {
				t.Fatalf("expected block %s, got %s at %s", want, report.Blocked, report.Step)
			}
			if data, e := json.Marshal(report); e != nil || strings.Contains(string(data), "private") || strings.Contains(string(data), dir) {
				t.Fatal("MCP details leaked")
			}
			if report.RuntimeRoots != "" && scenario != "unconfirmed" && scenario != "no-ack" && !report.IsolatedTools {
				t.Fatal("lost positive isolation confirmation")
			}
			if (sent || scenario == "probe") && (report.CWDIdentity != "exact" || report.ThreadCWDIdentity != "exact" || report.RuntimeRoots != "empty" || !report.Ephemeral || !report.RequirementsChecked || !report.IsolatedTools || !report.NoMCP || report.MCPInventory != "empty" || !report.RestrictedThread) {
				t.Fatal("admitted without scoped checks")
			}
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

func TestCheckoutDirectoryIdentity(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(base, "checkout")
	if err = os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	fd, err := os.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer fd.Close()
	if checkoutIdentity(dir, fd, dir) != "exact" {
		t.Fatal("original refused")
	}
	if checkoutIdentity(dir, nil, dir) != "unbound" {
		t.Fatal("missing descriptor")
	}
	alias := filepath.Join(base, "other")
	if err = os.Symlink(dir, alias); err != nil {
		t.Fatal(err)
	}
	if boundDirectory(checkoutIdentity(dir, fd, alias)) {
		t.Fatal("untrusted alias")
	}
	if err = os.Rename(dir, dir+"-before"); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if checkoutIdentity(dir, fd, dir) != "replaced" {
		t.Fatal("same spelling allowed replacement")
	}
}
