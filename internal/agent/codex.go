package agent

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"github.com/obahamondev/Minka/internal/domain"
	"io"
	"strings"
	"time"
)

type Codex struct{ Launcher Launcher }

func (Codex) Name() string { return "codex" }

type frame struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  json.RawMessage `json:"error"`
}
type notification struct {
	ThreadID string `json:"threadId"`
	TurnID   string `json:"turnId"`
	Turn     struct {
		ID, Status string
		Error      json.RawMessage
	}
	Item       struct{ Type, Text, Phase string }
	TokenUsage struct{ Total UsageSnapshot }
	RateLimits struct {
		Primary, Secondary *struct{ UsedPercent *float64 }
	}
}

const frameLimit = 2 << 20

type wire struct {
	conn     io.ReadWriteCloser
	frames   chan frame
	done     chan struct{}
	idle     time.Duration
	progress time.Time
	meter    Metrics
	result   Result
	request  Request
}

func (w *wire) read() {
	defer close(w.frames)
	scanner := bufio.NewScanner(w.conn)
	scanner.Buffer(make([]byte, 4096), frameLimit)
	for scanner.Scan() {
		var m frame
		if json.Unmarshal(scanner.Bytes(), &m) != nil {
			return
		}
		select {
		case w.frames <- m:
		case <-w.done:
			return
		}
	}
}
func (w *wire) send(ctx context.Context, v any) error {
	b, e := json.Marshal(v)
	if e != nil || len(b) > frameLimit {
		return ErrProtocol
	}
	written := make(chan error, 1)
	go func() { _, err := io.Copy(w.conn, strings.NewReader(string(b)+"\n")); written <- err }()
	select {
	case e := <-written:
		if e != nil {
			return domain.ErrUnknown
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(w.idle):
		return ErrIdle
	}
}
func (w *wire) notify(kind string) {
	switch kind {
	case "unknown":
		w.meter.UnknownEvents++
	case "tool_request":
		w.meter.ToolRequests++
	case "tool_result":
		w.meter.ToolResults++
	}
	if kind != "unknown" && kind != "rate" && kind != "usage" {
		w.progress = time.Now()
	}
	s := w.result.Session
	if w.request.Observe != nil {
		w.request.Observe(Event{kind, s.Thread, s.Turn, w.result.Tokens})
	}
}
func (w *wire) receive(ctx context.Context) (frame, error) {
	if e := ctx.Err(); e != nil {
		return frame{}, e
	}
	remaining := w.idle - time.Since(w.progress)
	if remaining <= 0 {
		return frame{}, ErrIdle
	}
	select {
	case <-ctx.Done():
		return frame{}, ctx.Err()
	case <-time.After(remaining):
		return frame{}, ErrIdle
	case m, ok := <-w.frames:
		if !ok {
			return frame{}, domain.ErrUnknown
		}
		if m.Method != "" && len(m.ID) != 0 {
			// Server-initiated requests are never grants, even for familiar tools.
			if strings.HasSuffix(m.Method, "/requestApproval") {
				w.notify("approval")
				return frame{}, ErrApproval
			}
			return frame{}, domain.ErrDenied
		}
		if m.Method == "model/rerouted" {
			return frame{}, domain.ErrDenied
		}
		if m.Method == "account/rateLimits/updated" {
			var n notification
			if json.Unmarshal(m.Params, &n) != nil {
				return frame{}, ErrProtocol
			}
			a, b := n.RateLimits.Primary, n.RateLimits.Secondary
			if a != nil {
				w.meter.PrimaryPercent = a.UsedPercent
			}
			if b != nil {
				w.meter.SecondaryPercent = b.UsedPercent
			}
			w.notify("rate")
			for _, value := range []*float64{w.meter.PrimaryPercent, w.meter.SecondaryPercent} {
				if value == nil {
					continue
				}
				if *value < 0 {
					return frame{}, ErrProtocol
				}
				if *value >= 100 {
					return frame{}, ErrQuota
				}
			}
		}
		if m.Method == "error" || len(m.Error) > 0 && string(m.Error) != "null" {
			if strings.Contains(string(m.Error)+string(m.Params), "usageLimitExceeded") {
				return frame{}, ErrQuota
			}
			return frame{}, ErrFailed
		}
		return m, nil
	}
}

type fields = map[string]any

func (w *wire) rpc(ctx context.Context, id int, method string, params fields, out any) error {
	if e := w.send(ctx, fields{"id": id, "method": method, "params": params}); e != nil {
		return e
	}
	for {
		m, e := w.receive(ctx)
		if e != nil {
			return e
		}
		if m.Method != "" {
			switch m.Method {
			case "thread/started", "thread/status/changed", "account/rateLimits/updated", "turn/started":
				continue
			}
			if strings.HasPrefix(m.Method, "item/") || m.Method == "turn/completed" {
				return ErrProtocol
			}
			w.notify("unknown")
			continue
		}
		var got int
		if json.Unmarshal(m.ID, &got) != nil || got != id || len(m.Result) == 0 || string(m.Result) == "null" || json.Unmarshal(m.Result, out) != nil {
			return ErrProtocol
		}
		w.progress = time.Now()
		return nil
	}
}
func (w *wire) start(ctx context.Context) error {
	r := w.request
	var hello struct{ UserAgent string }
	if e := w.rpc(ctx, 1, "initialize", fields{"clientInfo": fields{"name": "minka", "title": "Minka", "version": "0.1.0"}}, &hello); e != nil {
		return e
	}
	if strings.TrimSpace(hello.UserAgent) == "" {
		return ErrProtocol
	}
	if e := w.send(ctx, fields{"method": "initialized", "params": fields{}}); e != nil {
		return e
	}
	method := "thread/start"
	sandbox := "read-only"
	policy := fields{"type": "readOnly", "networkAccess": false}
	if r.Scope.Role == "implement" {
		sandbox = "workspace-write"
		policy = fields{"type": "workspaceWrite", "writableRoots": []string{"/work"}, "networkAccess": false, "excludeSlashTmp": true, "excludeTmpdirEnvVar": true}
	}
	params := fields{"cwd": "/work", "model": r.Scope.Model, "approvalPolicy": "on-request", "sandbox": sandbox}
	if r.Resume != nil {
		method = "thread/resume"
		params["threadId"] = r.Resume.Thread
	}
	var thread struct {
		Thread                     struct{ ID string }
		Model, Cwd, ApprovalPolicy string
		Sandbox                    struct {
			Type          string
			NetworkAccess *bool
			WritableRoots []string
		}
	}
	if e := w.rpc(ctx, 2, method, params, &thread); e != nil {
		return e
	}
	if !domain.ID(thread.Thread.ID) || r.Resume != nil && thread.Thread.ID != r.Resume.Thread || thread.Model != r.Scope.Model {
		return ErrProtocol
	}
	// Refuse an unexpected effective policy before sending the prompt.
	if thread.Cwd != "/work" || thread.ApprovalPolicy != "on-request" || thread.Sandbox.Type != policy["type"] || thread.Sandbox.NetworkAccess == nil || *thread.Sandbox.NetworkAccess {
		return domain.ErrDenied
	}
	for _, path := range thread.Sandbox.WritableRoots {
		if r.Scope.Role != "implement" || path != "/work" {
			return domain.ErrDenied
		}
	}
	w.result.Session.Thread = thread.Thread.ID
	if r.Checkpoint != nil {
		if e := r.Checkpoint(w.result.Session); e != nil {
			return e
		}
	}
	w.notify("thread")
	var turn struct{ Turn struct{ ID, Status string } }
	if e := w.rpc(ctx, 3, "turn/start", fields{"threadId": thread.Thread.ID, "input": []fields{{"type": "text", "text": r.Prompt}}, "effort": r.Scope.Effort, "sandboxPolicy": policy, "approvalPolicy": "on-request", "outputSchema": r.Schema}, &turn); e != nil {
		return e
	}
	if !domain.ID(turn.Turn.ID) || turn.Turn.Status == "failed" {
		return ErrProtocol
	}
	w.result.Session.Turn = turn.Turn.ID
	if r.Checkpoint != nil {
		if e := r.Checkpoint(w.result.Session); e != nil {
			return e
		}
	}
	w.notify("started")
	return nil
}
func (w *wire) stream(ctx context.Context) error {
	session := &w.result.Session
	var final string
	for {
		m, e := w.receive(ctx)
		if e != nil {
			return e
		}
		if m.Method == "" {
			return ErrProtocol
		}
		var n notification
		if json.Unmarshal(m.Params, &n) != nil {
			return ErrProtocol
		}
		if n.ThreadID != "" && n.ThreadID != session.Thread || n.TurnID != "" && n.TurnID != session.Turn {
			return ErrProtocol
		}
		switch m.Method {
		case "turn/started":
			if n.Turn.ID != session.Turn {
				return ErrProtocol
			}
		case "thread/tokenUsage/updated":
			if n.ThreadID != session.Thread || n.TurnID != session.Turn {
				return ErrProtocol
			}
			snapshot := n.TokenUsage.Total
			total := snapshot.TotalTokens
			if !snapshot.valid() || session.Total != nil && *total < *session.Total {
				return ErrProtocol
			}
			if session.Total == nil || *total > *session.Total {
				w.progress = time.Now()
			}
			w.meter.Cumulative = &snapshot
			base := int64(0)
			if w.request.Resume != nil {
				if w.request.Resume.Total == nil {
					session.Total = total
					continue
				}
				base = *w.request.Resume.Total
			}
			if *total < base {
				return ErrProtocol
			}
			delta := *total - base
			session.Total = total
			w.result.Tokens = &delta
			w.notify("usage")
			if w.request.MaxTokens != nil && delta > *w.request.MaxTokens {
				return domain.ErrBudget
			}
		case "item/started":
			if n.ThreadID != session.Thread || n.TurnID != session.Turn {
				return ErrProtocol
			}
			if n.Item.Type == "commandExecution" || n.Item.Type == "fileChange" || n.Item.Type == "mcpToolCall" {
				w.notify("tool_request")
			} else {
				w.notify("item")
			}
		case "item/completed":
			if n.ThreadID != session.Thread || n.TurnID != session.Turn {
				return ErrProtocol
			}
			if n.Item.Type == "agentMessage" && (n.Item.Phase == "" || n.Item.Phase == "final_answer") {
				final = n.Item.Text
			}
			if n.Item.Type == "commandExecution" || n.Item.Type == "fileChange" || n.Item.Type == "mcpToolCall" {
				w.notify("tool_result")
			} else {
				w.notify("item")
			}
		case "item/agentMessage/delta":
			if n.ThreadID != session.Thread || n.TurnID != session.Turn {
				return ErrProtocol
			}
			w.notify("delta")
		case "account/rateLimits/updated":
			continue
		case "turn/completed":
			if n.ThreadID != session.Thread || n.Turn.ID != session.Turn {
				return ErrProtocol
			}
			if n.Turn.Status != "completed" || len(n.Turn.Error) > 0 && string(n.Turn.Error) != "null" {
				return ErrFailed
			}
			b := []byte(final)
			if !json.Valid(b) || domain.Sensitive(b) || w.request.Validate(b) != nil {
				return ErrProtocol
			}
			w.result.Output = b
			w.notify("completed")
			return nil
		default:
			w.notify("unknown")
		}
	}
}
func (c Codex) Run(ctx context.Context, r Request) (Result, error) {
	if c.Launcher == nil || !r.Scope.Valid() || !r.Deadline.After(time.Now()) || r.Idle <= 0 || r.Idle > time.Hour || len(r.Prompt) == 0 || len(r.Prompt) > 256<<10 || domain.Sensitive([]byte(r.Prompt)) || !json.Valid(r.Schema) || r.Validate == nil {
		return Result{}, domain.ErrDenied
	}
	if r.Resume != nil && (r.Resume.Provider != c.Name() || r.Resume.Scope != r.Scope || !domain.ID(r.Resume.Thread)) {
		return Result{}, domain.ErrStale
	}
	ctx, cancel := context.WithDeadline(ctx, r.Deadline)
	defer cancel()
	start := time.Now()
	conn, e := c.Launcher.Open(ctx, r.Scope)
	if e != nil {
		return Result{}, e
	}
	w := &wire{progress: time.Now(), conn: conn, frames: make(chan frame, 8), done: make(chan struct{}), idle: r.Idle, request: r}
	w.result.Session = Session{Scope: r.Scope, Provider: c.Name()}
	defer conn.Close()
	defer close(w.done)
	go w.read()
	if e = w.start(ctx); e == nil {
		e = w.stream(ctx)
	}
	if e != nil && w.result.Session.Turn != "" && !errors.Is(e, ErrFailed) {
		interrupt, stop := context.WithTimeout(context.Background(), 150*time.Millisecond)
		defer stop()
		_ = w.send(interrupt, fields{"id": 4, "method": "turn/interrupt", "params": fields{"threadId": w.result.Session.Thread, "turnId": w.result.Session.Turn}})
	}
	w.meter.WallMS = time.Since(start).Milliseconds()
	w.result.Session.Metrics = &w.meter
	return w.result, e
}
