//go:build linux

package supervisor

import (
	"encoding/json"
	"github.com/obahamondev/Minka/internal/agent"
	"github.com/obahamondev/Minka/internal/domain"
	"sync"
)

type object = map[string]any

// guard accepts the bounded two-role protocol only. The preflight connection
// can never create a thread, start a turn, request a login or read a file.
// A live channel permits a single new thread and a single scoped turn.
type guard struct {
	mu                       sync.Mutex
	request                  Request
	pending, stage, pages    int
	thread, turn             string
	account, model, included bool
	serverID, output         string
	tokens                   int64
	invalid, complete        bool
}

func equal(a, b any) bool { return domain.Key(a) == domain.Key(b) }
func (g *guard) client(raw []byte) ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	var m struct {
		ID     *int
		Method string
		Params object
	}
	if domain.Strict(raw, &m) != nil || m.Params == nil || g.pending != 0 {
		return nil, domain.ErrDenied
	}
	id := 0
	if m.ID != nil {
		id = *m.ID
	}
	p := m.Params
	allow := false
	switch m.Method {
	case "initialize":
		allow = g.stage == 0 && id == 1 && equal(p, object{"clientInfo": object{"name": "minka", "title": "Minka", "version": "0.1.0"}})
		g.stage = 1
	case "initialized":
		allow = g.stage == 1 && m.ID == nil && len(p) == 0
		g.stage = 2
	case "account/read":
		allow = g.stage == 2 && id == 10 && equal(p, object{"refreshToken": false})
		g.stage = 3
	case "model/list":
		v := object{"modelProvider": "openai", "includeHidden": false, "limit": 100}
		if g.pages > 0 {
			cursor, ok := p["cursor"].(string)
			if !ok || cursor == "" || len(cursor) > 1024 {
				return nil, domain.ErrDenied
			}
			v["cursor"] = cursor
		}
		allow = g.stage == 3 && g.pages < 4 && id == 11+g.pages && equal(v, p)
		g.pages++
	case "account/rateLimits/read":
		allow = g.stage == 3 && g.pages > 0 && id == 15 && len(p) == 0
		g.stage = 4
	case "thread/start":
		if g.request.Action != "open" || g.request.Scope == nil {
			return nil, domain.ErrDenied
		}
		mode := "read-only"
		if g.request.Scope.Role == "implement" {
			mode = "workspace-write"
		}
		allow = g.account && g.model && g.included && g.stage == 4 && id == 2 && equal(p, object{"cwd": "/work", "model": g.request.Model, "modelProvider": "openai", "approvalPolicy": "on-request", "sandbox": mode})
		g.stage = 5
	case "turn/start":
		allow = g.stage == 5 && id == 3 && g.validTurn(p)
		g.stage = 6
	case "turn/interrupt":
		allow = g.stage == 6 && g.turn != "" && id == 4 && equal(p, object{"threadId": g.thread, "turnId": g.turn})
		g.stage = 7
	}
	if !allow {
		return nil, domain.ErrDenied
	}
	g.pending = id
	// Re-encode the validated values. No extra top-level fields are forwarded.
	out := object{"method": m.Method, "params": p}
	if m.ID != nil {
		out["id"] = id
	}
	return json.Marshal(out)
}
func (g *guard) validTurn(p object) bool {
	if g.request.Action != "open" || g.request.Scope == nil || !domain.ID(g.thread) || p["threadId"] != g.thread || p["effort"] != g.request.Effort || p["approvalPolicy"] != "on-request" || len(p) != 6 {
		return false
	}
	policy := object{"type": "readOnly", "networkAccess": false}
	if g.request.Scope.Role == "implement" {
		policy = object{"type": "workspaceWrite", "networkAccess": false, "writableRoots": []string{"/work"}, "excludeSlashTmp": true, "excludeTmpdirEnvVar": true}
	}
	if !equal(policy, p["sandboxPolicy"]) {
		return false
	}
	entries, ok := p["input"].([]any)
	if !ok || len(entries) != 1 {
		return false
	}
	entry, ok := entries[0].(object)
	if !ok || len(entry) != 2 || entry["type"] != "text" {
		return false
	}
	prompt, ok := entry["text"].(string)
	if !ok || len(prompt) == 0 || len(prompt) > 256<<10 || domain.Sensitive([]byte(prompt)) {
		return false
	}
	schema, ok := p["outputSchema"].(object)
	return ok && schema["type"] == "object" && schema["additionalProperties"] == false
}
func (g *guard) server(raw []byte) ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	var m struct {
		ID     *int
		Method string
		Result json.RawMessage
		Error  json.RawMessage
	}
	if json.Unmarshal(raw, &m) != nil {
		return nil, domain.ErrInvalid
	}
	if m.Method != "" {
		g.observe(m.Method, raw)
		// Let the controller classify tool approvals and interrupts. Its reply
		// cannot pass the outbound allowlist.
		return raw, nil
	}
	if m.ID == nil || *m.ID != g.pending || g.pending == 0 {
		return nil, domain.ErrDenied
	}
	id := g.pending
	g.pending = 0
	if len(m.Error) > 0 && string(m.Error) != "null" {
		return raw, nil
	}
	switch id {
	case 1:
		var hello struct{ UserAgent string }
		if json.Unmarshal(m.Result, &hello) != nil || hello.UserAgent == "" {
			return nil, domain.ErrDenied
		}
		g.serverID = domain.Hash([]byte(hello.UserAgent))
	case 10:
		// Drop account identifiers, email and plan details at the worker boundary.
		var v struct {
			Account            *struct{ Type string }
			RequiresOpenAIAuth *bool
		}
		if json.Unmarshal(m.Result, &v) != nil || v.Account == nil || v.RequiresOpenAIAuth == nil {
			return nil, domain.ErrDenied
		}
		g.account = v.Account.Type == "chatgpt" && *v.RequiresOpenAIAuth
		return json.Marshal(object{"id": id, "result": object{"requiresOpenaiAuth": *v.RequiresOpenAIAuth, "account": object{"type": v.Account.Type}}})
	case 11, 12, 13, 14:
		var page agent.CatalogPage
		if json.Unmarshal(m.Result, &page) != nil {
			return nil, domain.ErrDenied
		}
		g.model = g.model || page.Supports(g.request.Model, g.request.Effort)
	case 15:
		var q agent.AccountLimits
		if json.Unmarshal(m.Result, &q) != nil {
			return nil, domain.ErrDenied
		}
		g.included = q.Included()
	case 2, 3:
		var v struct{ Thread, Turn struct{ ID string } }
		if json.Unmarshal(m.Result, &v) != nil {
			return nil, domain.ErrInvalid
		}
		if id == 2 {
			g.thread = v.Thread.ID
		} else {
			g.turn = v.Turn.ID
		}
	}
	return raw, nil
}
