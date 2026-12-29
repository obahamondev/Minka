package engine

import (
	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/store"
	"github.com/obahamondev/Minka/internal/tracker"
	"testing"
	"time"
)

func TestTransientInspection(t *testing.T) {
	s := &Step{Output: artifacts.Bundle{}}
	w := store.Watch{Head: Base}
	if err := githubPending(s, w, tracker.RetryAfter{Delay: 2 * time.Minute}); err != nil || s.Result.Action != "retry" || s.Result.BackoffSeconds != 120 || len(s.Output["inspection.json"]) == 0 {
		t.Fatal(s.Result, err)
	}
	s.Result = store.Outcome{}
	if e := githubPending(s, w, tracker.Denied); e == nil || s.Result.Action == "retry" {
		t.Fatal("required failure treated as a transient check")
	}
}
