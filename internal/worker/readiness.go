//go:build linux

package worker

import (
	"context"
	"errors"
	"os"

	"github.com/obahamondev/Minka/internal/agent"
	"github.com/obahamondev/Minka/internal/codexpilot"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/workspace"
)

// Readiness keeps OS isolation separate from the model transport, approved
// account and independent checker. A probe never sends a ticket or prompt.
type Readiness struct {
	App        *agent.Preflight `json:"app_server,omitempty"`
	Isolation  string           `json:"os_isolation"`
	Supervisor string           `json:"supervisor"`
	Worker     string           `json:"worker_isolation"`
	Transport  string           `json:"model_transport"`
	Account    string           `json:"model_authorization"`
	Checker    string           `json:"independent_checker"`
	Ready      bool             `json:"ready_for_admission"`
}

func Diagnose(ctx context.Context, p *Profile) (Readiness, error) {
	r := Readiness{Isolation: "ok", Supervisor: "not_configured", Worker: "unverified", Transport: "unverified", Account: "unverified", Checker: "unverified"}
	osErr := workspace.Probe(ctx)
	if osErr != nil {
		r.Isolation = osErr.Error()
	}
	if p == nil {
		return r, errors.Join(osErr, ErrSupervisor)
	}
	v, _, err := p.exchange(ctx, Request{Action: "probe"})
	if err != nil {
		r.Supervisor = "unavailable"
		return r, errors.Join(osErr, err)
	}
	r.Supervisor = "ok"
	return r.assess(osErr, v, p.config().Checker.Validate() == nil && owned(p.WorkDir, os.ModeDir))
}
func (r Readiness) assess(osErr error, v Response, checker bool) (Readiness, error) {
	var e error
	status := func(yes bool) string {
		if yes {
			return "ok"
		}
		return "blocked"
	}
	r.Worker = status(v.WorkerIsolated)
	r.Transport = status(v.ModelTransport)
	r.Account = status(v.AccountAuthorized)
	r.Checker = status(v.CheckerReady && checker)
	if !v.WorkerIsolated {
		e = workspace.ErrIsolation
	}
	if !v.ModelTransport || !v.AccountAuthorized {
		e = errors.Join(e, ErrModel)
	}
	if !v.CheckerReady || !checker {
		e = errors.Join(e, ErrChecker)
	}
	if !v.Authorized || r.Supervisor != "ok" {
		e = errors.Join(e, domain.ErrDenied)
	}
	e = errors.Join(osErr, e)
	r.Ready = e == nil
	return r, e
}

// DiagnoseApp uses a new, isolated connection without any ticket, thread or turn.
func DiagnoseApp(ctx context.Context, p *Profile) (Readiness, error) {
	r, e := Diagnose(ctx, p)
	if e != nil {
		return r, e
	}
	_, conn, e := p.exchange(ctx, Request{Action: "preflight"})
	if e != nil {
		r.Ready = false
		return r, e
	}
	report, e := agent.ProbeAppServer(ctx, conn, p.Model, p.Effort)
	r.App = &report
	r.Ready = e == nil
	return r, e
}
func (p Profile) Config(ctx context.Context, current func(context.Context) (domain.Item, error)) (codexpilot.Config, error) {
	var empty codexpilot.Config
	if current == nil {
		return empty, domain.ErrInvalid
	}
	if _, e := Diagnose(ctx, &p); e != nil {
		return empty, e
	}
	v := p.config()
	v.Current = current
	return v, nil
}
