package release

import (
	"context"
	"fmt"
	"github.com/obahamondev/Minka/internal/domain"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type fakeDriver struct {
	rev    string
	writes int
}

func (d *fakeDriver) Check(context.Context, Binding) error { return nil }
func (d *fakeDriver) Apply(_ context.Context, b Binding, _ string, _ bool) error {
	d.writes++
	d.rev = b.Revision
	return nil
}
func (d *fakeDriver) Current(context.Context, Binding) (string, error) { return d.rev, nil }

type round func(*http.Request) (*http.Response, error)

func (f round) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestRollback(t *testing.T) {
	ctx := t.Context()
	_, p, _, _ := setup()
	dest := Destination{Resource: "service", ProbeURL: "https://service.invalid/check"}
	p.Profile.DestinationHash = domain.Key(dest)
	p.Profile.PermitRollback = true
	p.Profile.SchemaCompatible = true
	cur := Binding{p, dest, "v2"}
	old := cur
	old.Revision = "v1"
	a := old.Plan.Artifact
	a.Digest = domain.Key("previous")
	a.RegistryRef = "ecr@" + a.Digest
	a.Source = "18aa8b079a5f5f251788b77a7f87091be63d31f0"
	a.Checks = []Check{{"ci", a.Source, "passed", a.Digest, 1}}
	var e error
	old.Plan, e = NewPlan(a, p.Profile, a.Source)
	if e != nil {
		t.Fatal(e)
	}
	d := &fakeDriver{rev: "v1"}
	now := time.Now().Add(-10 * time.Second)
	b := &Broker{clock: func() time.Time { now = now.Add(time.Second); return now }, Monitor: monitor, Targets: map[string]Binding{cur.Key(): cur, old.Key(): old}, Driver: d, Transport: round(func(r *http.Request) (*http.Response, error) {
		data := fmt.Sprintf(`{"source":%q,"digest":%q,"ready":true,"healthy":true,"smoke":true}`, a.Source, a.Digest)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(data))}, nil
	})}
	if _, e = b.Deploy(ctx, p, domain.Key("unauthorized")); e == nil {
		t.Fatal("production accepted through staging")
	}
	first, e := b.Inspect(ctx, old.Key())
	if e != nil {
		t.Fatal(e)
	}
	first.At -= 2
	good, e := b.Verify(ctx, first)
	if e != nil || !good.Valid(old.Plan) {
		t.Fatal(e)
	}
	d.rev = "v2"
	live, e := b.Inspect(ctx, cur.Key())
	if e != nil {
		t.Fatal(e)
	}
	bad := Evidence{Receipt: live, LiveSource: live.Source, LiveDigest: live.Digest, Observed: time.Now().Unix()}
	if _, e = Recover(ctx, b, p, old.Plan, bad, good); e == nil || d.writes != 0 {
		t.Fatal("default allow")
	}
	b.Production = true
	b.Permit = func(_ context.Context, action string, _ Binding, _ string) error {
		if action != "rollback" {
			return domain.ErrDenied
		}
		return nil
	}
	r, e := Recover(ctx, b, p, old.Plan, bad, good)
	if e != nil || r.Revision != "v1" || d.writes != 1 {
		t.Fatal(e, r)
	}
	if _, e = Recover(ctx, b, p, old.Plan, bad, good); e == nil || d.writes != 1 {
		t.Fatal("duplicate rollback")
	}
}
func TestVercelPreview(t *testing.T) {
	ctx := t.Context()
	stage, _, _, _ := setup()
	dest := Destination{Account: "team_demo", Resource: "prj_demo", ProbeURL: "https://preview.invalid/version"}
	stage.Profile.DestinationHash = domain.Key(dest)
	stage.Profile.Target = "vercel"
	stage.Artifact.Type = "vercel_prebuilt"
	v := Binding{stage, dest, "dpl_demo"}
	client := Vercel{Team: dest.Account, Project: dest.Resource, Token: func(context.Context) ([]byte, error) { return []byte("fixture"), nil }, Transport: round(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" || r.URL.Query().Get("teamId") != dest.Account {
			t.Fatal("unexpected mutation")
		}
		data := fmt.Sprintf(`{"id":"dpl_demo","projectId":"prj_demo","readyState":"READY","meta":{"minkaDigest":%q,"minkaSource":%q}}`, v.Plan.Artifact.Digest, v.Plan.Artifact.Source)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(data))}, nil
	})}
	if e := client.Apply(ctx, v, domain.Key("preview"), false); e != nil {
		t.Fatal(e)
	}
}
