// Package agent is a provider-independent, one-turn runtime port.
// The scheduler owns admission, retries and credential policy.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/obahamondev/Minka/internal/domain"
	"io"
	"slices"
	"time"
)

var (
	ErrProtocol = errors.New("invalid runtime response")
	ErrApproval = errors.New("manual approval required")
	ErrQuota    = errors.New("provider quota unavailable")
	ErrIdle     = errors.New("runtime idle timeout")
	ErrFailed   = errors.New("provider turn failed")
)

type Scope struct {
	Run, Role, Input, Workspace, Account, Policy, Model, Effort string
	Epoch                                                       int64
}

func (s Scope) Valid() bool {
	return domain.Digest(s.Run) && domain.Digest(s.Input) && domain.Digest(s.Policy) && s.Epoch > 0 && domain.ID(s.Account) && domain.ID(s.Workspace) && domain.ID(s.Model) && slices.Contains([]string{"low", "medium", "high"}, s.Effort) && slices.Contains([]string{"triage", "investigate", "spec", "implement", "qa_plan", "review"}, s.Role)
}

// UsageSnapshot is cumulative for a provider thread. Raw messages,
// commands, tool arguments and credentials are never retained.
type UsageSnapshot struct {
	TotalTokens, InputTokens, CachedInputTokens, OutputTokens, ReasoningOutputTokens *int64
}

func (u UsageSnapshot) valid() bool {
	if u.TotalTokens == nil {
		return false
	}
	for _, v := range []*int64{u.TotalTokens, u.InputTokens, u.CachedInputTokens, u.OutputTokens, u.ReasoningOutputTokens} {
		if v != nil && *v < 0 {
			return false
		}
	}
	return true
}

type Metrics struct {
	Server, Output                           string `json:",omitempty"`
	Access                                   Preflight
	WallMS                                   int64
	Cumulative                               *UsageSnapshot
	PrimaryPercent, SecondaryPercent         *float64
	UnknownEvents, ToolRequests, ToolResults int
}
type Session struct {
	Scope                  Scope
	Provider, Thread, Turn string
	Total                  *int64
	Metrics                *Metrics `json:",omitempty"`
}
type Event struct {
	Kind, Thread, Turn string
	Tokens             *int64
}
type Request struct {
	Checkpoint func(Session) error
	MaxTokens  *int64
	Scope      Scope
	Resume     *Session
	Deadline   time.Time
	Idle       time.Duration
	Prompt     string
	Schema     json.RawMessage
	Validate   func([]byte) error
	Observe    func(Event)
}
type Result struct {
	Session Session
	Output  json.RawMessage
	Tokens  *int64
}
type Runtime interface {
	Name() string
	Run(context.Context, Request) (Result, error)
}

// Launcher returns a supervised, isolated channel. Close must unblock reads
// and writes and terminate the owned process tree. There is no default host
// process, credential search or model fallback.
type Launcher interface {
	Open(context.Context, Scope) (io.ReadWriteCloser, error)
}
