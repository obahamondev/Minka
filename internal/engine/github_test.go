package engine

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/domain"

	"github.com/obahamondev/Minka/internal/store"
	"github.com/obahamondev/Minka/internal/tracker"
	"github.com/obahamondev/Minka/internal/workflow"
)

type checkTransport func(*http.Request) (*http.Response, error)

func (f checkTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestFinalChecksInspectExactSHA(t *testing.T) {
	const head = "431dff1773ff8d991c3494966511c099733a6c0e"
	client := tracker.Client{Binding: tracker.Binding{ID: "github:demo", Project: "demo", Provider: "github", Scope: "example/demo", Ready: "ready"}, PublicRead: true}
	answer := `{"total_count":0,"check_runs":[]}`
	client.Transport = checkTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/branches/main") {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"name":"main","protected":true,"commit":{"sha":"` + head + `"}}`))}, nil
		}
		if r.Method != "GET" || !strings.Contains(r.URL.Path, "/commits/"+head+"/check-runs") {
			t.Fatal(r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(answer))}, nil
	})
	gate := GitHubChecks{Client: client, Policy: tracker.ReviewPolicy{Base: "main", Checks: []tracker.RequiredCheck{{Name: "check", AppID: 7}}}}
	step := Step{Lease: store.Lease{Run: &store.Run{Workflow: workflow.Workflow{Mode: "preview"}, Profile: store.Profile{Project: "demo"}}, Node: workflow.Node{ID: "post_merge_ci", Kind: "check"}}, Inputs: Inputs{"merge": {"release.sha": []byte(head)}}, Output: artifacts.Bundle{}}
	step.Run.Profile.Base = strings.Repeat("a", 40)
	gateID := domain.Key("gate")
	step.Run.Records = map[string]store.Record{"ci_merge_gate": {Output: gateID}}
	if e := step.Inputs["merge"].JSON("merge-proof.json", tracker.MergeProof{Base: step.Run.Profile.Base, Head: strings.Repeat("b", 40), Final: head, Tree: strings.Repeat("c", 40), Gate: gateID, Subject: domain.Key("receipt"), Merged: 1700000000}); e != nil {
		t.Fatal(e)
	}
	if e := gate.Execute(context.Background(), &step); e != nil || step.Result.Action != "event" || step.Result.Watch.Head != head {
		t.Fatal(e)
	}
	answer = `{"total_count":1,"check_runs":[{"id":3,"name":"check","app":{"id":7},"head_sha":"` + head + `","status":"completed","conclusion":"success","completed_at":"2026-01-01T00:00:00Z"}]}`
	step.Result = store.Outcome{Action: "ok"}
	if e := gate.Execute(t.Context(), &step); e != nil || !strings.Contains(string(step.Output["checks.json"]), head) {
		t.Fatal(e)
	}
}
