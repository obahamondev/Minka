package agent

import (
	"github.com/obahamondev/Minka/internal/domain"
)

// Capabilities describes adapter behavior, never current authentication or
// quota. A project binds one provider and protocol without automatic fallback.
type Capabilities struct {
	Provider, Protocol                                       string
	Fresh, Structured, Interrupt, Checkpoints, Usage, Resume bool
}
type Adapter interface {
	Runtime
	Capabilities() Capabilities
}

func (c Capabilities) Supports(provider string, budget domain.Budget) bool {
	return c.Provider == provider && domain.ID(provider) && domain.ID(c.Protocol) && c.Fresh && c.Structured && c.Interrupt && c.Checkpoints && (budget.Tokens == nil || c.Usage)
}
func (c Codex) Capabilities() Capabilities {
	return Capabilities{Provider: c.Name(), Protocol: "app-server.v2", Fresh: true, Structured: true, Interrupt: true, Checkpoints: true, Usage: true, Resume: true}
}

var _ Adapter = Codex{}
