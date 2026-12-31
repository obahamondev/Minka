//go:build linux

package supervisor

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestNoAuthorityInPreflight(t *testing.T) {
	for _, mode := range []string{"preflight", "account", "model", "quota", "allowed", "extra-access", "repeat-turn"} {
		t.Run(mode, func(t *testing.T) {
			req := sample(example())
			req.Action = "open"
			req.Scope = &Scope{Role: "spec"}
			if mode == "preflight" {
				req.Action = "preflight"
				req.Scope = nil
			}
			g := guard{request: req}
			frame := func(id int, method string, params object) error {
				v := object{"method": method, "params": params}
				if id > 0 {
					v["id"] = id
				}
				raw, _ := json.Marshal(v)
				_, e := g.client(raw)
				return e
			}
			rpc := func(id int, name string, p object, out object) {
				t.Helper()
				if e := frame(id, name, p); e != nil {
					t.Fatal(name, e)
				}
				if id == 0 {
					return
				}
				raw, _ := json.Marshal(object{"id": id, "result": out})
				response, e := g.server(raw)
				if e != nil || strings.Contains(string(response), "account@example.invalid") {
					t.Fatal("unsafe server response", e)
				}
			}
			rpc(1, "initialize", object{"clientInfo": object{"name": "minka", "title": "Minka", "version": "0.1.0"}}, object{"userAgent": "mock"})
			rpc(0, "initialized", object{}, nil)
			identity := "chatgpt"
			if mode == "account" {
				identity = "apiKey"
			}
			rpc(10, "account/read", object{"refreshToken": false}, object{"account": object{"type": identity, "email": "account@example.invalid"}, "requiresOpenaiAuth": true})
			model := req.Model
			if mode == "model" {
				model = "unapproved"
			}
			rpc(11, "model/list", object{"modelProvider": "openai", "limit": 100, "includeHidden": false}, object{"data": []object{{"model": model, "supportedReasoningEfforts": []object{{"reasoningEffort": "medium"}}}}})
			rpc(15, "account/rateLimits/read", object{}, object{"rateLimits": object{}, "ordinaryUsageAllowed": mode != "quota"})
			start := object{"model": req.Model, "modelProvider": "openai", "cwd": "/work", "sandbox": "read-only", "approvalPolicy": "on-request"}
			if mode != "allowed" && mode != "extra-access" && mode != "repeat-turn" {
				if frame(2, "thread/start", start) == nil {
					t.Fatal("unapproved thread")
				}
				return
			}
			rpc(2, "thread/start", start, object{"thread": object{"id": "thread"}})
			data := object{"threadId": "thread", "effort": "medium", "approvalPolicy": "on-request", "sandboxPolicy": object{"type": "readOnly", "networkAccess": mode == "extra-access"}, "input": []object{{"type": "text", "text": "structured task"}}, "outputSchema": object{"type": "object", "additionalProperties": false}}
			if mode == "extra-access" {
				if frame(3, "turn/start", data) == nil {
					t.Fatal("extra permissions")
				}
				return
			}
			rpc(3, "turn/start", data, object{"turn": object{"id": "one"}})
			if mode == "repeat-turn" {
				if frame(3, "turn/start", data) == nil {
					t.Fatal("second turn")
				}
				return
			}
			rpc(4, "turn/interrupt", object{"threadId": "thread", "turnId": "one"}, object{})
		})
	}
	for _, method := range []string{"account/login/start", "thread/resume", "command/exec", "fs/readFile", "turn/start"} {
		g := guard{request: Request{Action: "preflight"}}
		b, _ := json.Marshal(object{"method": method, "params": object{}})
		if _, e := g.client(b); e == nil {
			t.Fatal(method)
		}
	}
}
