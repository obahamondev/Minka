// Package portable owns a separate experimental pilot, never a fallback
// for a failed Linux check. The controller is the only candidate writer.
package portable

import (
	"context"
	"crypto/rand"
	"github.com/obahamondev/Minka/internal/agent"
	"github.com/obahamondev/Minka/internal/domain"
	"io"
	"os"
	"time"
)

const DefaultCLI = "/Applications/ChatGPT.app/Contents/Resources/codex-cli/CodexCLI.app/Contents/MacOS/codex"
const Basis = "minka.macos-structured-actions.v1"

type Native struct{ CLI, Pin, Profile string }

// Worker must supply a private, fresh directory and a single-use transport.
// It must not look up credentials on the controller's behalf.
type Worker interface {
	Open(ctx context.Context, pinnedCLI string, report *Report) (*Channel, error)
}
type Channel struct {
	io.Reader
	io.Writer
	Directory string
	Checkout  *os.File
	CloseFunc func() error
}

func (c *Channel) Close() error { return c.CloseFunc() }

type Report struct {
	Basis           string             `json:"basis"`
	Stage           string             `json:"stage"`
	CLI             string             `json:"cli_digest,omitempty"`
	Version         string             `json:"cli_version,omitempty"`
	Signed          bool               `json:"verified_openai_signature"`
	ProfileSource   string             `json:"profile_source,omitempty"`
	AmbientExcluded bool               `json:"ambient_profile_ignored,omitempty"`
	Canaries        bool               `json:"sandbox_canaries"`
	App             agent.ScopedReport `json:"app"`
}

func call(ctx context.Context, w Worker, cli string, c agent.ScopedCall) (agent.Result, Report, error) {
	report := Report{Basis: Basis}
	ch, e := w.Open(ctx, cli, &report)
	if e != nil {
		return agent.Result{}, report, e
	}
	if !report.Canaries || !domain.Digest(report.CLI) || cli != "" && cli != report.CLI {
		ch.Close()
		return agent.Result{}, report, domain.ErrDenied
	}
	c.Directory = ch.Directory
	c.Checkout = ch.Checkout
	res, app, e := agent.ScopedTurn(ctx, ch, c)
	report.App = app
	report.Stage = app.Step
	if closeErr := ch.Close(); closeErr != nil {
		report.Stage = "cleanup"
		return agent.Result{}, report, closeErr
	}
	return res, report, e
}
func Probe(ctx context.Context, w Worker, model string) (Report, error) {
	if !domain.ID(model) {
		return Report{Basis: Basis, Stage: "model-id-required"}, domain.ErrInvalid
	}
	ctx, stop := context.WithTimeout(ctx, 90*time.Second)
	defer stop()
	_, r, e := call(ctx, w, "", agent.ScopedCall{Salt: domain.Key(rand.Text()), Probe: true, Request: agent.Request{Scope: agent.Scope{Model: model, Effort: "low"}}})
	return r, e
}

// Catalog is an operator aid. It selects neither a model nor a thread.
func Catalog(ctx context.Context, w Worker) (Report, error) {
	ctx, stop := context.WithTimeout(ctx, 90*time.Second)
	defer stop()
	_, r, e := call(ctx, w, "", agent.ScopedCall{Salt: domain.Key(rand.Text()), Probe: true, Catalog: true, Request: agent.Request{Scope: agent.Scope{Effort: "low"}}})
	return r, e
}
