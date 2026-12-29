package tracker

import (
	"encoding/json"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/store"
	"github.com/obahamondev/Minka/internal/workflow"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func trackerDB(t *testing.T, c Client) Intake {
	t.Helper()
	db, err := store.SQLite(t.Context(), filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	raw, err := os.ReadFile("../../workflows/mvp.yaml")
	if err != nil {
		t.Fatal(err)
	}
	w, err := workflow.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	w.Mode = "preview"
	return Intake{Adapter: c, State: db, Workflow: w, Profile: store.Profile{Project: c.Binding.Project, Version: "v1", Policy: domain.Key(c.Binding), Base: strings.Repeat("a", 40), Target: "ecs-fargate", Build: "container", Scenario: "test"}}
}
func parseIssue(t *testing.T, c Client, raw string) domain.Item {
	t.Helper()
	var v githubIssue
	if json.Unmarshal([]byte(raw), &v) != nil {
		t.Fatal("invalid test issue")
	}
	i, e := c.githubItem(t.Context(), v)
	if e != nil {
		t.Fatal(e)
	}
	return i
}
func TestCommentWatermark(t *testing.T) {
	ctx := t.Context()
	c := github()
	later := strings.Replace(issue, "00:00:00", "00:01:00", 1)
	c.Transport = transport(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" || !strings.HasSuffix(r.URL.Path, "/issues/17") {
			t.Fatal(r.Method, r.URL)
		}
		return reply(200, later), nil
	})
	s := trackerDB(t, c)
	item := parseIssue(t, c, issue)
	a, e := s.accept(ctx, Event{"initial", item})
	if e != nil {
		t.Fatal(e)
	}
	r, e := s.State.Load(ctx, a.ID)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.Refresh(ctx, r); e != nil {
		t.Fatal(e)
	}
	delayed := strings.NewReplacer("00:00:00", "00:00:40", "Details", "outdated").Replace(issue)
	stale, e := s.accept(ctx, Event{"late", parseIssue(t, c, delayed)})
	if e != nil || !stale.Stale || stale.ID != a.ID {
		t.Fatal(stale, e)
	}
	if ids, e := s.State.List(ctx); e != nil || len(ids) != 1 {
		t.Fatal(ids, e)
	}
	next := strings.NewReplacer("00:00:00", "00:01:10", "Details", "amended").Replace(issue)
	changed, e := s.accept(ctx, Event{"edit", parseIssue(t, c, next)})
	if e != nil || changed.ID == a.ID || changed.Stale || changed.Duplicate {
		t.Fatal(changed, e)
	}
	old, e := s.State.Load(ctx, a.ID)
	if e != nil || old.State != "superseded" {
		t.Fatal(e, old.State)
	}
}
