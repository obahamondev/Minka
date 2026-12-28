package release

import (
	"context"
	"encoding/json"
	"github.com/obahamondev/Minka/internal/domain"
	"io"
	"net/http"
	"net/url"
	"time"
)

// Destination is a reviewed binding, never agent-supplied infrastructure.
type Destination struct{ Account, Region, Resource, Slot, Container, ProbeURL string }
type Binding struct {
	Plan        Plan
	Destination Destination
	Revision    string
}

func (b Binding) Key() string { return domain.Key(b.Plan.Release, b.Plan.Profile.Hash(), b.Revision) }
func (b Binding) Valid() bool {
	p, e := NewPlan(b.Plan.Artifact, b.Plan.Profile, b.Plan.Artifact.Source)
	u, err := url.Parse(b.Destination.ProbeURL)
	return e == nil && p.Release == b.Plan.Release && domain.ID(b.Revision) && b.Destination.Resource != "" && domain.Key(b.Destination) == p.Profile.DestinationHash && err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.RawQuery == "" && u.Fragment == ""
}

// A driver must check a pre-provisioned immutable revision against the
// selected digest before moving traffic, then read the live revision.
type Driver interface {
	Check(context.Context, Binding) error
	Apply(context.Context, Binding, string, bool) error
	Current(context.Context, Binding) (string, error)
}
type Broker struct {
	Targets   map[string]Binding
	Driver    Driver
	Transport http.RoundTripper
	// Permit checks the active lease, operator policy and operation journal.
	// The default is deny. A rollback requires a separate grant.
	Permit     func(context.Context, string, Binding, string) error
	Production bool
}

var _ Deployer = (*Broker)(nil)

func (b *Broker) find(p Plan) (Binding, error) {
	for _, v := range b.Targets {
		if v.Valid() && domain.Key(p) == domain.Key(v.Plan) {
			return v, nil
		}
	}
	return Binding{}, domain.ErrDenied
}
func (b *Broker) switchTo(ctx context.Context, p Plan, key, action string) (Receipt, error) {
	if !domain.Digest(key) || b.Driver == nil || b.Permit == nil {
		return Receipt{}, domain.ErrDenied
	}
	v, e := b.find(p)
	if e != nil {
		return Receipt{}, e
	}
	if p.Profile.Environment == "production" && !b.Production {
		return Receipt{}, domain.ErrDenied
	}
	if e = b.Driver.Check(ctx, v); e != nil {
		return Receipt{}, e
	}
	if e = b.Permit(ctx, action, v, key); e != nil {
		return Receipt{}, e
	}
	if e = b.Driver.Apply(ctx, v, key, action == "rollback"); e != nil {
		return Receipt{}, e
	}
	receipt, e := b.Inspect(ctx, v.Key())
	if e != nil {
		return Receipt{}, domain.ErrUnknown
	}
	return receipt, nil
}
func (b *Broker) Deploy(ctx context.Context, p Plan, key string) (Receipt, error) {
	if p.Profile.Environment != "staging" {
		return Receipt{}, domain.ErrDenied
	}
	return b.switchTo(ctx, p, key, "deploy")
}
func (b *Broker) Inspect(ctx context.Context, key string) (Receipt, error) {
	v, ok := b.Targets[key]
	if !ok || !v.Valid() || v.Key() != key || b.Driver == nil {
		return Receipt{}, domain.ErrDenied
	}
	revision, e := b.Driver.Current(ctx, v)
	if e != nil {
		return Receipt{}, e
	}
	if revision != v.Revision {
		return Receipt{}, domain.ErrUnknown
	}
	if e = b.Driver.Check(ctx, v); e != nil {
		return Receipt{}, e
	}
	p := v.Plan
	return Receipt{key, p.Release, p.Profile.Environment, p.Artifact.Source, p.Artifact.Digest, p.Profile.Hash(), revision, time.Now().Unix()}, nil
}

// Verify requires both the provider-reported revision and a fresh application
// probe returning the running source, digest, readiness and scenario outcome.
func (b *Broker) Verify(ctx context.Context, r Receipt) (Evidence, error) {
	v, ok := b.Targets[r.ID]
	if !ok || !r.Match(v.Plan) || r.Revision != v.Revision {
		return Evidence{}, domain.ErrStale
	}
	if _, e := b.Inspect(ctx, r.ID); e != nil {
		return Evidence{}, e
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, v.Destination.ProbeURL, nil)
	if e != nil {
		return Evidence{}, domain.ErrInvalid
	}
	client := http.Client{Transport: b.Transport, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, e := client.Do(req)
	if e != nil {
		return Evidence{}, domain.ErrUnknown
	}
	defer response.Body.Close()
	body, e := io.ReadAll(io.LimitReader(response.Body, 65537))
	if e != nil || len(body) > 65536 {
		return Evidence{}, domain.ErrUnknown
	}
	var status struct {
		Source, Digest        string
		Ready, Healthy, Smoke bool
	}
	if json.Unmarshal(body, &status) != nil {
		return Evidence{}, domain.ErrUnknown
	}
	return Evidence{r, status.Source, status.Digest, status.Ready, status.Healthy && response.StatusCode == 200, status.Smoke, time.Now().Unix()}, nil
}
func (b *Broker) Promote(ctx context.Context, stage, prod Plan, v Evidence, g Grant, key string) (Receipt, error) {
	if e := Authorize(stage, prod, v, g, time.Now()); e != nil {
		return Receipt{}, e
	}
	if _, e := b.Inspect(ctx, v.Receipt.ID); e != nil {
		return Receipt{}, e
	}
	return b.switchTo(ctx, prod, key, "promote")
}
func (b *Broker) Rollback(ctx context.Context, current, previous Receipt, key string) (Receipt, error) {
	from, ok := b.Targets[current.ID]
	to, known := b.Targets[previous.ID]
	if !ok || !known || !current.Match(from.Plan) || !previous.Match(to.Plan) || current.Profile != previous.Profile || current.Environment != "production" || !from.Plan.Profile.PermitRollback || !from.Plan.Profile.SchemaCompatible || current.Release == previous.Release {
		return Receipt{}, ErrIncident
	}
	if _, e := b.Inspect(ctx, current.ID); e != nil {
		return Receipt{}, ErrIncident
	}
	return b.switchTo(ctx, to.Plan, key, "rollback")
}
