package agent

import (
	"context"
	"github.com/obahamondev/Minka/internal/domain"
	"io"
	"strings"
	"time"
)

// Preflight contains only capability results. It never includes account
// details, catalog contents, prompts, session history or provider responses.
type Preflight struct {
	SignedOut      bool `json:"signed_out,omitempty"`
	Initialized    bool `json:"initialized"`
	ChatGPT        bool `json:"chatgpt_account"`
	ModelAndEffort bool `json:"model_and_effort"`
	IncludedUsage  bool `json:"ordinary_usage_allowed"`
}
type limits struct {
	Primary, Secondary   *struct{ UsedPercent *float64 }
	SpendControlReached  *bool
	RateLimitReachedType *string
}

func (w *wire) limits(v limits) error {
	if v.SpendControlReached != nil && *v.SpendControlReached || v.RateLimitReachedType != nil {
		return ErrQuota
	}
	if v.Primary != nil {
		w.meter.PrimaryPercent = v.Primary.UsedPercent
	}
	if v.Secondary != nil {
		w.meter.SecondaryPercent = v.Secondary.UsedPercent
	}
	for _, used := range []*float64{w.meter.PrimaryPercent, w.meter.SecondaryPercent} {
		if used == nil {
			continue
		}
		if *used < 0 {
			return ErrProtocol
		}
		if *used >= 100 {
			return ErrQuota
		}
	}
	return nil
}

type CatalogPage struct {
	Data []struct {
		Model                     string
		Hidden                    bool
		SupportedReasoningEfforts []struct{ ReasoningEffort string }
	}
	NextCursor *string
}

func (page CatalogPage) Supports(model, effort string) bool {
	for _, entry := range page.Data {
		if !entry.Hidden && entry.Model == model {
			for _, option := range entry.SupportedReasoningEfforts {
				if option.ReasoningEffort == effort {
					return true
				}
			}
		}
	}

	return false
}

type AccountLimits struct {
	OrdinaryUsageAllowed *bool
	RateLimits           *limits
}

func (q AccountLimits) Included() bool {
	return q.OrdinaryUsageAllowed != nil && *q.OrdinaryUsageAllowed && q.RateLimits != nil && new(wire).limits(*q.RateLimits) == nil
}

// inspect runs before thread/start, on an isolated and explicitly authorized
// supervisor connection. This never starts a login or requests a token refresh.
func (w *wire) inspect(ctx context.Context, model, effort string, report *Preflight) error {
	var hello struct{ UserAgent string }
	init := fields{"clientInfo": fields{"name": "minka", "title": "Minka", "version": "0.1.0"}}
	if w.portable != nil {
		init["capabilities"] = fields{"experimentalApi": true}
	}
	if e := w.rpc(ctx, 1, "initialize", init, &hello); e != nil {
		return e
	}
	if strings.TrimSpace(hello.UserAgent) == "" {
		return ErrProtocol
	}
	initialized := fields{"method": "initialized"}
	if w.portable == nil {
		initialized["params"] = fields{}
	}
	if e := w.send(ctx, initialized); e != nil {
		return e
	}

	w.meter.Server = domain.Hash([]byte(hello.UserAgent))
	report.Initialized = true
	identity, err := w.readIdentity(ctx, 10, report)
	if err != nil {
		return err
	}
	p := w.portable
	for offset := 0; offset <= 20; offset += 20 {
		if p != nil && p.RoutingReady && !p.RoutingRechecked {
			report.ChatGPT = false
			identity, err = w.recheckRouting(ctx, identity, report)
			if err != nil {
				return err
			}
		}
		report.ChatGPT = true
		var state admissionUsage
		if err := w.catalogAndLimits(ctx, model, effort, report, &state, offset); err != nil {
			return err
		}
		if p != nil {
			if p.RoutingReady && !p.RoutingRechecked {
				// The startup event overtook model/list or usage. Discard those
				// observations and reacquire them once under the checked owner.
				p.Models = nil
				report.ModelAndEffort = false
				continue
			}
			if identity.UserID == "" && state.AccountID == "" {
				return w.blocked("missing_identity", domain.ErrDenied)
			}
			if id := identity.workspaceID(); id != "" && state.AccountID != "" && id != state.AccountID {
				return w.blocked("usage_owner_mismatch", domain.ErrDenied)
			}
			p.AccountBinding = domain.Key("minka.portable.account.v1", p.Salt, identity.UserID, state.AccountID)
		}
		report.IncludedUsage = true
		return nil
	}
	return domain.ErrDenied
}

type admissionUsage struct {
	AccountLimits
	AccountID string
}

func (w *wire) catalogAndLimits(ctx context.Context, model, effort string, report *Preflight, state *admissionUsage, offset int) error {
	params := fields{"limit": 100, "includeHidden": false, "modelProvider": "openai"}
	for i := 0; i < 4; i++ {
		var page CatalogPage
		if e := w.rpc(ctx, offset+11+i, "model/list", params, &page); e != nil {
			return e
		}
		if w.portable != nil {
			for _, m := range page.Data {
				if !m.Hidden && domain.ID(m.Model) && !domain.Sensitive([]byte(m.Model)) && page.Supports(m.Model, effort) && len(w.portable.Models) < 80 {
					w.portable.Models = append(w.portable.Models, m.Model)
				}
			}
		}
		report.ModelAndEffort = page.Supports(model, effort)
		if report.ModelAndEffort || page.NextCursor == nil || *page.NextCursor == "" {
			break
		}
		if len(*page.NextCursor) > 1024 || *page.NextCursor == params["cursor"] {
			return ErrProtocol
		}
		params["cursor"] = *page.NextCursor
	}
	// Only the explicit portable inventory operation can omit a model.
	// It returns before profile, thread, prompt and turn dispatch.
	if !report.ModelAndEffort && (w.portable == nil || model != "") {
		return domain.ErrDenied
	}
	if e := w.rpc(ctx, offset+15, "account/rateLimits/read", fields{}, state); e != nil {
		return e
	}
	if state.OrdinaryUsageAllowed == nil || state.RateLimits == nil {
		return w.blocked("allowance_unknown", ErrQuota)
	}
	if !*state.OrdinaryUsageAllowed {
		return w.blocked("allowance_denied", ErrQuota)
	}
	if e := w.limits(*state.RateLimits); e != nil {
		return e
	}
	return nil
}

// ProbeAppServer consumes and closes a dedicated, non-turn channel.
func ProbeAppServer(ctx context.Context, conn io.ReadWriteCloser, model, effort string) (Preflight, error) {
	var report Preflight
	if conn == nil {
		return report, domain.ErrDenied
	}
	defer conn.Close()
	if !domain.ID(model) || effort != "low" && effort != "medium" && effort != "high" {
		return report, domain.ErrDenied
	}
	ctx, stop := context.WithTimeout(ctx, 30*time.Second)
	defer stop()
	w := &wire{conn: conn, frames: make(chan frame, 8), progress: time.Now(), idle: 10 * time.Second, done: make(chan struct{})}
	defer close(w.done)
	go w.read()
	e := w.inspect(ctx, model, effort, &report)
	return report, e
}
