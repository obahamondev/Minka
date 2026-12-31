package agent

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/obahamondev/Minka/internal/domain"
)

// Account and workspace identifiers are used in memory only. Never return the
// envelope, backend origin, contact details or server errors in a report.
type accountSnapshot struct {
	Account *struct {
		Type string `json:"type"`
	} `json:"account"`
	RequiresOpenAIAuth *bool  `json:"requiresOpenaiAuth"`
	UserID             string `json:"userId"`
	Workspace          *struct {
		ID string `json:"chatgptAccountId"`
	} `json:"workspaceRouting"`
}

func (a accountSnapshot) workspaceID() string {
	if a.Workspace == nil {
		return ""
	}
	return a.Workspace.ID
}

func (w *wire) blocked(code string, err error) error {
	if p := w.portable; p != nil && p.Blocked == "" {
		p.Blocked = code
	}
	return err
}

// Only the portable handshake can reconcile the single initial routing
// notification documented for the same owner. It is never an authorization.
// Login, logout, owner changes and all updates after admission remain fatal.
func (w *wire) accountUpdate(m frame) error {
	p := w.portable
	if p == nil {
		return domain.ErrDenied
	}
	var n struct {
		Mode   string `json:"authMode"`
		Reason string `json:"reason"`
	}
	if json.Unmarshal(m.Params, &n) != nil || n.Reason != "workspaceRoutingReady" || n.Mode != "chatgpt" {
		return w.blocked("account_changed", domain.ErrDenied)
	}
	if !p.Initialized || p.RoutingReady || (p.Step != "account/read" && p.Step != "model/list" && p.Step != "account/rateLimits/read") {
		return w.blocked("unexpected_routing_update", domain.ErrDenied)
	}
	p.RoutingReady = true
	return nil
}

func (w *wire) readIdentity(ctx context.Context, id int, report *Preflight) (accountSnapshot, error) {
	var a accountSnapshot
	if err := w.rpc(ctx, id, "account/read", fields{"refreshToken": false}, &a); err != nil {
		return accountSnapshot{}, err
	}
	report.SignedOut = a.Account == nil && a.RequiresOpenAIAuth != nil && *a.RequiresOpenAIAuth
	switch {
	case a.RequiresOpenAIAuth == nil:
		return accountSnapshot{}, w.blocked("account_schema", ErrProtocol)
	case !*a.RequiresOpenAIAuth:
		return accountSnapshot{}, w.blocked("auth_not_required", domain.ErrDenied)
	case a.Account == nil:
		return accountSnapshot{}, w.blocked("signed_out", domain.ErrDenied)
	case a.Account.Type != "chatgpt":
		return accountSnapshot{}, w.blocked("not_chatgpt", domain.ErrDenied)
	case w.portable != nil && a.Workspace != nil && a.Workspace.ID == "":
		return accountSnapshot{}, w.blocked("workspace_schema", ErrProtocol)
	}
	return a, nil
}

type managedPolicy struct {
	AllowLocal                                                      *bool
	AllowedLoginMethods, AllowedModelProviders, AllowedSandboxModes []string
	AllowedApprovalPolicies                                         []json.RawMessage
	AllowedPermissionProfiles                                       map[string]bool
	ModelProvider                                                   *string
}

func (m *managedPolicy) allowsPilot() bool {
	// A null requirements object or omitted optional lists mean no managed
	// constraint on that dimension. An explicit empty allowlist denies it.
	if m == nil {
		return true
	}
	if m.AllowLocal != nil && !*m.AllowLocal || m.ModelProvider != nil && *m.ModelProvider != "openai" ||
		m.AllowedLoginMethods != nil && !slices.Contains(m.AllowedLoginMethods, "chatgpt") ||
		m.AllowedModelProviders != nil && !slices.Contains(m.AllowedModelProviders, "openai") ||
		m.AllowedSandboxModes != nil && !slices.Contains(m.AllowedSandboxModes, "read-only") {
		return false
	}
	if ok, set := m.AllowedPermissionProfiles[PilotProfile]; set && !ok {
		return false
	}
	return m.AllowedApprovalPolicies == nil || slices.ContainsFunc(m.AllowedApprovalPolicies, func(raw json.RawMessage) bool {
		return string(raw) == `"on-request"`
	})
}

func (w *wire) checkRequirements(ctx context.Context) error {
	var result struct{ Requirements json.RawMessage }
	// The protocol specifies no params for configRequirements/read.
	if e := w.rpc(ctx, 18, "configRequirements/read", nil, &result); e != nil {
		return e
	}
	var policy *managedPolicy
	if json.Unmarshal(result.Requirements, &policy) != nil {
		return w.blocked("requirements_schema", ErrProtocol)
	}
	if !policy.allowsPilot() {
		return w.blocked("managed_policy", domain.ErrDenied)
	}
	w.portable.RequirementsChecked = true
	return nil
}

func (w *wire) recheckRouting(ctx context.Context, first accountSnapshot, report *Preflight) (accountSnapshot, error) {
	if err := w.checkRequirements(ctx); err != nil {
		return accountSnapshot{}, err
	}
	second, err := w.readIdentity(ctx, 19, report)
	if err != nil {
		return accountSnapshot{}, err
	}
	if first.workspaceID() == "" || second.workspaceID() == "" {
		return accountSnapshot{}, w.blocked("missing_routing_owner", domain.ErrDenied)
	}
	if first.UserID != second.UserID || first.workspaceID() != second.workspaceID() {
		return accountSnapshot{}, w.blocked("identity_changed", domain.ErrDenied)
	}
	w.portable.RoutingRechecked = true
	return second, nil
}

// The bundled App Server distinguishes account selection errors from routing
// discovery failures. Interpret only the matched method, request ID and
// standard numeric code. Never echo provider text or optional error data.
func (w *wire) accountError(m frame) error {
	if w.portable == nil || w.portable.Step != "account/read" || m.Method != "" {
		return ErrFailed
	}
	var payload struct{ Code int }
	var id int
	if json.Unmarshal(m.ID, &id) != nil || (id != 10 && id != 19) || json.Unmarshal(m.Error, &payload) != nil {
		return ErrFailed
	}
	switch payload.Code {
	case -32603:
		return w.blocked("account_routing_error", ErrFailed)
	case -32600:
		return w.blocked("account_request_rejected", ErrFailed)
	case -32601, -32602:
		return w.blocked("account_rpc_incompatible", ErrProtocol)
	}
	return ErrFailed
}

// Only fixed labels cross the CLI boundary. Do not pass through arbitrary
// RPC messages, numeric error payloads, request data or account metadata.
func (w *wire) explain(err error) {
	if err == nil {
		return
	}
	switch {
	case errors.Is(err, ErrProtocol):
		w.blocked("protocol", err)
	case errors.Is(err, ErrQuota):
		w.blocked("quota", err)
	case errors.Is(err, ErrFailed):
		w.blocked("server_error", err)
	case errors.Is(err, domain.ErrUnknown):
		w.blocked("transport", err)
	case errors.Is(err, ErrIdle), errors.Is(err, context.DeadlineExceeded):
		w.blocked("timeout", err)
	case errors.Is(err, context.Canceled):
		w.blocked("canceled", err)
	default:
		w.blocked("denied", err)
	}
}
