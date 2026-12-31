package release

import (
	"context"
	"encoding/json"
	"github.com/obahamondev/Minka/internal/domain"
	"io"
	"net/http"
	"regexp"
	"time"
)

// Vercel promotes an already uploaded, verified prebuilt deployment.
// The CI publisher must attach minkaDigest and minkaSource metadata.
type Vercel struct {
	Team, Project string
	Token         func(context.Context) ([]byte, error)
	Transport     http.RoundTripper
}

var resourceID = regexp.MustCompile("^[A-Za-z0-9_-]{1,128}$")

func (v Vercel) call(ctx context.Context, t Binding, method, path string, out any) error {
	if !t.Valid() || v.Token == nil || t.Plan.Profile.Target != "vercel" || t.Destination.Resource != v.Project || t.Destination.Account != v.Team || !resourceID.MatchString(v.Team) || !resourceID.MatchString(v.Project) || !resourceID.MatchString(t.Revision) {
		return domain.ErrDenied
	}
	token, e := v.Token(ctx)
	if e != nil || len(token) == 0 {
		return domain.ErrDenied
	}
	defer clear(token)
	req, e := http.NewRequestWithContext(ctx, method, "https://api.vercel.com"+path+"?teamId="+v.Team, nil)
	if e != nil {
		return domain.ErrInvalid
	}
	req.Header.Set("Authorization", "Bearer "+string(token))
	client := http.Client{Timeout: 15 * time.Second, Transport: v.Transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, e := client.Do(req)
	if e != nil {
		return domain.ErrUnknown
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return domain.ErrDenied
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return domain.ErrUnknown
	}
	if out != nil && json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out) != nil {
		return domain.ErrUnknown
	}
	return nil
}
func (v Vercel) Check(ctx context.Context, t Binding) error {
	var d struct {
		ID, ProjectID, ReadyState string
		Meta                      struct{ MinkaDigest, MinkaSource string }
	}
	if e := v.call(ctx, t, "GET", "/v13/deployments/"+t.Revision, &d); e != nil {
		return e
	}
	if d.ID != t.Revision || d.ProjectID != v.Project || d.ReadyState != "READY" || d.Meta.MinkaDigest != t.Plan.Artifact.Digest || d.Meta.MinkaSource != t.Plan.Artifact.Source {
		return domain.ErrStale
	}
	return nil
}
func (v Vercel) Current(ctx context.Context, t Binding) (string, error) {
	if t.Plan.Profile.Environment == "staging" {
		return t.Revision, v.Check(ctx, t)
	}
	var p struct {
		Targets struct{ Production struct{ ID string } }
	}
	if e := v.call(ctx, t, "GET", "/v9/projects/"+v.Project, &p); e != nil {
		return "", e
	}
	return p.Targets.Production.ID, nil
}
func (v Vercel) Apply(ctx context.Context, t Binding, key string, rollback bool) error {
	if !domain.Digest(key) {
		return domain.ErrDenied
	}
	if e := v.Check(ctx, t); e != nil {
		return e
	}
	if t.Plan.Profile.Environment == "staging" {
		return nil
	}
	path := "/v10/projects/" + v.Project + "/promote/" + t.Revision
	if rollback {
		path = "/v1/projects/" + v.Project + "/rollback/" + t.Revision
	}
	return v.call(ctx, t, "POST", path, nil)
}
