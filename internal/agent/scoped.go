package agent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
)

// ScopedReport describes what this client actually observed. It is not a
// Linux supervisor attestation. AccountBinding is local and salted per run.
type ScopedReport struct {
	Preflight
	RoutingReady         bool     `json:"workspace_routing_ready"`
	RequirementsChecked  bool     `json:"requirements_checked"`
	RoutingRechecked     bool     `json:"routing_rechecked"`
	Blocked              string   `json:"blocked_reason,omitempty"`
	Step                 string   `json:"step"`
	ProfileAllowed       bool     `json:"profile_allowed"`
	CWDIdentity          string   `json:"cwd_identity,omitempty"`
	ThreadCWDIdentity    string   `json:"thread_cwd_identity,omitempty"`
	RuntimeRoots         string   `json:"runtime_roots,omitempty"`
	Ephemeral            bool     `json:"ephemeral_thread"`
	IsolatedTools        bool     `json:"isolated_dynamic_tools"`
	MCPInventory         string   `json:"mcp_inventory,omitempty"`
	NoMCP                bool     `json:"no_mcp"`
	RestrictedThread     bool     `json:"restricted_thread"`
	Models               []string `json:"available_models,omitempty"`
	Salt, AccountBinding string   `json:"-"`
}

const PilotProfile = "minka42"

// Reject unexpected tools, subagents and permission requests. Primary
// enforcement happens at thread creation, before any user input is sent.
func allowedScopedEvent(m frame) bool {
	switch m.Method {
	case "item/started", "item/completed":
		var n notification
		if json.Unmarshal(m.Params, &n) != nil {
			return false
		}
		switch n.Item.Type {
		case "userMessage", "agentMessage", "reasoning", "plan":
			return true
		}
		return false
	case "mcpServer/startupStatus/updated", "mcpServerStatus/updated", "thread/settings/updated", "thread/permissions/updated", "thread/compacted",
		"item/commandExecution/outputDelta", "item/fileChange/outputDelta", "item/mcpToolCall/progress",
		"turn/diff/updated", "hook/started", "hook/completed", "thread/tokenUsage/reset":
		return false
	}
	return true
}

type ScopedCall struct {
	Directory, Salt, Binding string
	Checkout                 *os.File
	Request                  Request
	Catalog                  bool // inventory only, never a selectable worker profile
	Probe                    bool // create an empty, ephemeral thread, never start a turn
}

// ScopedTurn uses a single process connection for account, permissions,
// thread and (optionally) one structured answer. No session resumption.
// Ownership of the dedicated, authenticated transport transfers here.
func ScopedTurn(ctx context.Context, conn io.ReadWriteCloser, c ScopedCall) (Result, ScopedReport, error) {
	rep := ScopedReport{Salt: c.Salt, Step: "input"}
	if conn == nil {
		return Result{}, rep, domain.ErrDenied
	}
	defer conn.Close()
	r := c.Request
	if c.Catalog && (!c.Probe || r.Scope.Model != "" || r.Prompt != "" || c.Binding != "") {
		return Result{}, rep, domain.ErrDenied
	}
	if !filepath.IsAbs(c.Directory) || filepath.Clean(c.Directory) != c.Directory || c.Directory == "/" ||
		!domain.Digest(c.Salt) || (!c.Catalog && !domain.ID(r.Scope.Model)) || r.Scope.Effort != "low" || r.Resume != nil {
		return Result{}, rep, domain.ErrDenied
	}
	if !c.Probe && (!r.Scope.Valid() || r.Scope.Role != "spec" && r.Scope.Role != "implement" ||
		!domain.Digest(c.Binding) || !r.Deadline.After(time.Now()) || r.Deadline.After(time.Now().Add(30*time.Minute)) ||
		len(r.Prompt) == 0 || len(r.Prompt) > 32<<10 || domain.Sensitive([]byte(r.Prompt)) || !json.Valid(r.Schema) ||
		r.Validate == nil || r.MaxTokens == nil || *r.MaxTokens < 1 || *r.MaxTokens > 30000) {
		return Result{}, rep, domain.ErrDenied
	}
	if c.Probe {
		r.Deadline = time.Now().Add(55 * time.Second)
	}
	ctx, cancel := context.WithDeadline(ctx, r.Deadline)
	defer cancel()
	start := time.Now()
	w := &wire{conn: conn, frames: make(chan frame, 8), done: make(chan struct{}), progress: start, idle: 90 * time.Second, request: r, portable: &rep}
	w.result.Session = Session{Scope: r.Scope, Provider: "codex"}
	defer close(w.done)
	go w.read()
	rep.Step = "account-model-allowance"
	if e := w.inspect(ctx, r.Scope.Model, r.Scope.Effort, &rep.Preflight); e != nil {
		w.explain(e)
		return Result{}, rep, e
	}
	if c.Catalog {
		rep.Step = "catalog-only"
		rep.AccountBinding = ""
		return Result{}, rep, nil
	}
	rep.Models = nil
	w.meter.Access = rep.Preflight
	if !c.Probe && rep.AccountBinding != c.Binding {
		return Result{}, rep, domain.ErrStale
	}
	if e := w.restrictedThread(ctx, c.Directory, c.Checkout); e != nil {
		w.explain(e)
		return Result{}, rep, e
	}
	if c.Probe {
		rep.Step = "checked-without-turn"
		return Result{}, rep, nil
	}
	if r.Checkpoint != nil {
		rep.Step = "claim"
		if e := r.Checkpoint(w.result.Session); e != nil {
			return Result{}, rep, e
		}
	}
	rep.Step = "turn/start"
	var turn struct{ Turn struct{ ID, Status string } }
	thread := w.result.Session.Thread
	if e := w.rpc(ctx, 3, "turn/start", fields{
		"threadId": thread, "input": []fields{{"type": "text", "text": r.Prompt}},
		"effort": r.Scope.Effort, "environments": []any{}, "approvalPolicy": "on-request",
		"approvalsReviewer": "user", "outputSchema": r.Schema,
	}, &turn); e != nil {
		return Result{}, rep, e
	}
	if !domain.ID(turn.Turn.ID) || turn.Turn.Status == "failed" {
		return Result{}, rep, ErrProtocol
	}
	w.result.Session.Turn = turn.Turn.ID
	rep.Step = "turn/stream"
	e := w.stream(ctx)
	if e != nil && !errors.Is(e, ErrFailed) {
		bounded, stop := context.WithTimeout(context.Background(), 300*time.Millisecond)
		_ = w.send(bounded, fields{"id": 4, "method": "turn/interrupt", "params": fields{"threadId": thread, "turnId": turn.Turn.ID}})
		stop()
	}
	if e != nil {
		return Result{}, rep, e
	}
	w.meter.WallMS = time.Since(start).Milliseconds()
	w.result.Session.Metrics = &w.meter
	if w.result.Tokens == nil || *w.result.Tokens <= 0 || w.meter.ToolRequests != 0 || w.meter.ToolResults != 0 {
		return Result{}, rep, ErrProtocol
	}
	rep.Step = "completed"
	return w.result, rep, nil
}

func (w *wire) restrictedThread(ctx context.Context, dir string, pinned *os.File) error {
	report := w.portable
	report.Step = "checkout"
	if checkoutIdentity(dir, pinned, dir) != "exact" {
		return w.blocked("checkout_unbound", domain.ErrDenied)
	}
	if !report.RequirementsChecked {
		if err := w.checkRequirements(ctx); err != nil {
			return err
		}
	}
	report.Step = "permissionProfile/list"
	var profiles struct {
		Data []struct {
			ID      string
			Allowed bool
		}
	}
	if e := w.rpc(ctx, 16, report.Step, fields{"cwd": dir}, &profiles); e != nil {
		return e
	}
	for _, p := range profiles.Data {
		if p.ID == PilotProfile {
			report.ProfileAllowed = p.Allowed
		}
	}
	if !report.ProfileAllowed {
		return domain.ErrDenied
	}
	report.Step = "thread/start"
	var t struct {
		IsolatedDynamicTools bool
		Thread               struct {
			ID, Cwd   string
			Ephemeral bool
		}
		Model, ModelProvider, Cwd, ApprovalPolicy, ApprovalsReviewer string
		RuntimeWorkspaceRoots, InstructionSources                    []string
		ActivePermissionProfile                                      *struct {
			ID      string
			Extends *string
		}
		Sandbox struct {
			Type          string
			NetworkAccess *bool
			WritableRoots []string
		}
	}
	req := fields{
		"cwd": dir, "model": w.request.Scope.Model, "modelProvider": "openai", "allowProviderModelFallback": false,
		"approvalPolicy": "on-request", "approvalsReviewer": "user", "permissions": PilotProfile,
		"runtimeWorkspaceRoots": []string{}, "environments": []any{}, "dynamicTools": []any{},
		"isolatedDynamicTools": true, "ephemeral": true,
		"developerInstructions": "Use only the supplied ticket data and JSON schema. No external tools or actions.",
		"baseInstructions":      "Return the requested JSON only. No tools, commands, external data, subagents, file operations or approvals.",
	}
	if e := w.rpc(ctx, 2, report.Step, req, &t); e != nil {
		return e
	}
	report.Step = "effective-profile"
	// The host acknowledges isolation separately from filesystem identity.
	report.IsolatedTools = t.IsolatedDynamicTools
	report.Ephemeral = t.Thread.Ephemeral
	report.CWDIdentity = checkoutIdentity(dir, pinned, t.Cwd)
	report.ThreadCWDIdentity = checkoutIdentity(dir, pinned, t.Thread.Cwd)
	report.RuntimeRoots = runtimeRootState(t.RuntimeWorkspaceRoots)
	switch {
	case !t.IsolatedDynamicTools:
		return w.blocked("isolation_unconfirmed", domain.ErrDenied)
	case !t.Thread.Ephemeral:
		return w.blocked("thread_persistent", domain.ErrDenied)
	case !domain.ID(t.Thread.ID):
		return w.blocked("invalid_thread", ErrProtocol)
	case t.Model != w.request.Scope.Model || t.ModelProvider != "openai":
		return w.blocked("model_changed", domain.ErrDenied)
	case !boundDirectory(report.CWDIdentity):
		return w.blocked("cwd_unbound", domain.ErrDenied)
	case !boundDirectory(report.ThreadCWDIdentity):
		return w.blocked("thread_cwd_unbound", domain.ErrDenied)
	// A fresh explicitly isolated thread has no selected environments.
	// The effective roots are exactly [], never missing, null or writable.
	case t.RuntimeWorkspaceRoots == nil:
		return w.blocked("runtime_roots_unreported", domain.ErrDenied)
	case len(t.RuntimeWorkspaceRoots) != 0:
		return w.blocked("unexpected_runtime_roots", domain.ErrDenied)
	case t.ApprovalPolicy != "on-request" || t.ApprovalsReviewer != "user":
		return w.blocked("reviewer_changed", domain.ErrDenied)
	case t.ActivePermissionProfile == nil || t.ActivePermissionProfile.ID != PilotProfile || t.ActivePermissionProfile.Extends != nil:
		return w.blocked("profile_changed", domain.ErrDenied)
	case len(t.InstructionSources) != 0:
		return w.blocked("inherited_instructions", domain.ErrDenied)
	case t.Sandbox.Type != "readOnly" || t.Sandbox.NetworkAccess == nil || *t.Sandbox.NetworkAccess || len(t.Sandbox.WritableRoots) != 0:
		return w.blocked("sandbox_changed", domain.ErrDenied)
	}
	if err := w.verifyThreadInventory(ctx, t.Thread.ID); err != nil {
		return err
	}
	if checkoutIdentity(dir, pinned, t.Cwd) != report.CWDIdentity || checkoutIdentity(dir, pinned, t.Thread.Cwd) != report.ThreadCWDIdentity {
		report.Step = "checkout"
		return w.blocked("checkout_changed", domain.ErrDenied)
	}
	w.result.Session.Thread = t.Thread.ID
	report.RestrictedThread = true
	return nil
}

// Inventory must belong to this isolated thread. The unscoped method reads
// global registrations and can discover unrelated servers. Never filter by
// server, connector, or environment, and never accept a partial page.
func (w *wire) verifyThreadInventory(ctx context.Context, id string) error {
	p := w.portable
	if !p.IsolatedTools || !domain.ID(id) {
		return w.blocked("isolation_unconfirmed", domain.ErrDenied)
	}
	var page struct {
		Data       []struct{} `json:"data"`
		NextCursor *string    `json:"nextCursor"`
	}
	err := w.rpc(ctx, 17, "mcpServerStatus/list", fields{"threadId": id, "limit": 1, "detail": "toolsAndAuthOnly"}, &page)
	if err != nil {
		switch {
		case errors.Is(err, ErrFailed):
			p.MCPInventory = "rpc_error"
			return w.blocked("mcp_rpc_error", err)
		case errors.Is(err, ErrProtocol):
			p.MCPInventory = "invalid_response"
			return w.blocked("mcp_response_invalid", err)
		case errors.Is(err, domain.ErrDenied), errors.Is(err, ErrApproval):
			p.MCPInventory = "interrupted"
			return w.blocked("mcp_inventory_interrupted", err)
		default:
			p.MCPInventory = "unavailable"
			return err
		}
	}
	switch {
	case page.Data == nil:
		p.MCPInventory = "missing_data"
		return w.blocked("mcp_data_missing", ErrProtocol)
	case len(page.Data) > 0:
		p.MCPInventory = "registered"
		return w.blocked("mcp_registered", domain.ErrDenied)
	case page.NextCursor != nil:
		p.MCPInventory = "incomplete"
		return w.blocked("mcp_pagination", domain.ErrDenied)
	}
	p.MCPInventory = "empty"
	p.NoMCP = true
	return nil
}

// Compare only the requested path and the two standard macOS private aliases.
// Never resolve an arbitrary server-supplied path. Even a byte-identical name
// must still point to the private directory opened before the canaries.
func checkoutIdentity(dir string, pinned *os.File, reported string) string {
	if pinned == nil || pinned.Name() != dir || dir == "/" || !filepath.IsAbs(dir) || filepath.Clean(dir) != dir {
		return "unbound"
	}
	if reported == "" {
		return "missing"
	}
	if !filepath.IsAbs(reported) || filepath.Clean(reported) != reported {
		return "invalid"
	}
	result := "exact"
	if reported != dir {
		if dir != "/private"+reported || (!strings.HasPrefix(reported, "/var/") && !strings.HasPrefix(reported, "/tmp/")) {
			return "different"
		}
		result = "system_alias"
	}
	resolved, e := filepath.EvalSymlinks(reported)
	if e != nil || resolved != dir {
		return "unverified"
	}
	before, e := pinned.Stat()
	if e != nil || !before.IsDir() || before.Mode().Perm() != 0700 {
		return "unverified"
	}
	actual, e := os.Stat(reported)
	if e != nil || !os.SameFile(before, actual) {
		return "replaced"
	}
	return result
}

func boundDirectory(identity string) bool { return identity == "exact" || identity == "system_alias" }

func runtimeRootState(roots []string) string {
	switch {
	case roots == nil:
		return "unreported"
	case len(roots) == 0:
		return "empty"
	case len(roots) == 1:
		return "one"
	default:
		return "multiple"
	}
}
