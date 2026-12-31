package tracker

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/store"
	"github.com/obahamondev/Minka/internal/workflow"
)

func TestSignalReinspection(t *testing.T) {
	ctx := t.Context()
	client := github()
	state, e := store.SQLite(ctx, filepath.Join(t.TempDir(), "queue.sqlite"))
	if e != nil {
		t.Fatal(e)
	}
	defer state.Close()
	raw, e := os.ReadFile("../../workflows/mvp.yaml")
	if e != nil {
		t.Fatal(e)
	}
	w, e := workflow.Parse(raw)
	if e != nil {
		t.Fatal(e)
	}
	w.Mode = "preview"
	head := "431dff1773ff8d991c3494966511c099733a6c0e"
	base := "18aa8b079a5f5f251788b77a7f87091be63d31f0"
	b := client.Binding
	profile := store.Profile{Project: b.Project, Version: "v1", Policy: domain.Key(b), Base: base, Target: "preview", Build: "go", Scenario: "test"}
	s := Intake{client, state, w, profile}
	client.Transport = transport(func(r *http.Request) (*http.Response, error) { return reply(200, "["+issue+"]"), nil })
	page, e := client.Discover(ctx, "")
	if e != nil || len(page.Items) != 1 {
		t.Fatal(e)
	}
	admitted, e := s.accept(ctx, Event{"origin", page.Items[0]})
	if e != nil {
		t.Fatal(e)
	}
	id := admitted.ID
	claim := func() *store.Lease {
		l, e := state.Claim(ctx, id, time.Minute)
		if e != nil {
			t.Fatal(e)
		}
		return l
	}
	for range 8 {
		l := claim()
		if l == nil {
			r, err := state.Load(ctx, id)
			if err != nil || r.Wait == nil || r.Wait.Node != "spec_gate" {
				t.Fatal(err)
			}
			if err = state.Decide(ctx, store.Decision{Run: id, Actor: "reviewer", Subject: r.Wait.Subject, Delivery: "permission", Allow: true}); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if e = state.Complete(ctx, *l, store.Outcome{Action: "ok", Manifest: domain.Key(l.Node.ID), Tokens: new(int64)}); e != nil {
			t.Fatal(e)
		}
	}
	park := func() *store.Run {
		l := claim()
		if l == nil || l.Node.ID != "ci" {
			t.Fatal("CI was not reevaluated")
		}
		watch := &store.Watch{Binding: b.ID, Scope: domain.Key(b), Pull: 17, Head: head}
		if e = state.Complete(ctx, *l, store.Outcome{Action: "event", Reason: "source_signal", Watch: watch}); e != nil {
			t.Fatal(e)
		}
		r, e := state.Load(ctx, id)
		if e != nil || r.State != "waiting" || r.Active != "" || r.Wait == nil || r.Wait.Watch == nil {
			t.Fatal(e)
		}
		return r
	}
	before := park()
	if e = state.Wake(ctx, id, before.Wait.Subject, "source_signal", "manual"); !errors.Is(e, domain.ErrStale) {
		t.Fatal("bypassed event authentication")
	}
	send := func(event, delivery, fields string, correct bool) int {
		body := `{"repository":{"full_name":"demo/service"},` + fields + `}`
		req := httptest.NewRequest("POST", "/events", strings.NewReader(body))
		req.Header.Set("X-GitHub-Event", event)
		req.Header.Set("X-GitHub-Delivery", delivery)
		if correct {
			req.Header.Set("X-Hub-Signature-256", "sha256="+signature(body))
		}
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, req)
		return rec.Code
	}
	check := fmt.Sprintf(`"check_run":{"head_sha":%q,"conclusion":"failure"}`, head)
	if send("check_run", "a", check, false) != 403 || send("status", "stale", fmt.Sprintf(`"sha":%q`, base), true) != 202 {
		t.Fatal("signature or stale event")
	}
	if current, err := state.Load(ctx, id); err != nil || current.Version != before.Version {
		t.Fatal("stale notice changed run", err)
	}
	pull := fmt.Sprintf(`"pull_request":{"number":17,"head":{"repo":{"full_name":"demo/service"},"sha":%q}}`, head)
	cases := []struct{ event, body string }{{"check_run", check}, {"status", fmt.Sprintf(`"sha":%q`, head)}, {"pull_request", pull}, {"pull_request_review", pull + fmt.Sprintf(`,"review":{"commit_id":%q}`, head)}}
	for k, tc := range cases {
		if send(tc.event, tc.event, tc.body, true) != 202 {
			t.Fatal(tc.event)
		}
		current, err := state.Load(ctx, id)
		if err != nil || current.State != "queued" || current.Wait != nil || current.Usage.Turns != before.Usage.Turns || current.Records["ci"].State == "succeeded" {
			t.Fatal("notice became authority", err)
		}
		if k < len(cases)-1 {
			r := park()
			if send(tc.event, tc.event, tc.body, true) != 202 || send(tc.event, "copy-"+tc.event, tc.body, true) != 202 {
				t.Fatal("repeat")
			}
			if after, err := state.Load(ctx, id); err != nil || after.Version != r.Version {
				t.Fatal("replay reawakened a later wait")
			}
		}
	}
	if send("deployment_status", "deployment", fmt.Sprintf(`"deployment":{"sha":%q,"environment":"staging"}`, head), true) != 202 {
		t.Fatal("deployment signal")
	}
	if send("status", "status", fmt.Sprintf(`"sha":%q`, base), true) != 400 {
		t.Fatal("conflicting delivery accepted")
	}
}
