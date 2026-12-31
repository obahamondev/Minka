package portable

import (
	"encoding/json"
	"fmt"
	"github.com/obahamondev/Minka/internal/domain"
	"os"
	"strings"
	"testing"
	"time"
)

func TestTrustedActionsInputs(t *testing.T) {
	for path, want := range trustedInputs {
		b, e := os.ReadFile("../../" + path)
		if e != nil || domain.Hash(b) != want {
			t.Fatal("unreviewed CI input", path)
		}
	}
}
func TestRunBinding(t *testing.T) {
	sha := strings.Repeat("b", 40)
	cp := Checkpoint{Status: "waiting_for_independent_ci", Basis: Basis, Base: strings.Repeat("a", 40), Development: &Turn{Completed: time.Unix(1, 0)}}
	r := runInfo{ID: 10, HeadSHA: sha, HeadBranch: candidateBranch + "test", Path: workflow, Status: "completed", Conclusion: "success", Event: "push", RunAttempt: 1}
	r.Repository.FullName = repo
	var head commit
	if json.Unmarshal([]byte(fmt.Sprintf(`{"sha":%q,"parents":[{"sha":%q}],"files":[{"filename":%q,"status":"added"}]}`, sha, cp.Base, CandidatePath)), &head) != nil {
		t.Fatal("bad fixture")
	}
	var list jobs
	list.Total = 2
	for i, kind := range []string{"build", "qa"} {
		var j job
		raw := fmt.Sprintf(`{"id":%d,"run_id":10,"run_attempt":1,"head_sha":%q,"status":"completed","conclusion":"success","name":"PILOT-42 %s","completed_at":"2026-01-01T00:00:00Z","steps":[{"name":"Bind reviewed candidate","status":"completed","conclusion":"success"},{"name":"Isolated %s","status":"completed","conclusion":"success"}]}`, i+1, sha, kind, kind)
		if json.Unmarshal([]byte(raw), &j) != nil {
			t.Fatal("bad fixture")
		}
		list.Jobs = append(list.Jobs, j)
	}
	if _, e := r.verify(cp, sha, 10, 1, head, list); e != nil {
		t.Fatal(e)
	}
	for _, change := range []func(*job){
		func(j *job) { j.HeadSHA = cp.Base }, func(j *job) { j.Attempt++ }, func(j *job) { j.Name = "PILOT-42 build" },
		func(j *job) { j.Steps = j.Steps[:1] }, func(j *job) { j.Conclusion = "skipped" },
	} {
		bad := jobs{Total: 2, Jobs: append([]job{}, list.Jobs...)}
		change(&bad.Jobs[1])
		if _, e := r.verify(cp, sha, 10, 1, head, bad); e == nil {
			t.Fatal("accepted unrelated or incomplete CI")
		}
	}
	head.Files[0].Filename = "other.go"
	if _, e := r.verify(cp, sha, 10, 1, head, list); e == nil {
		t.Fatal("wrong candidate")
	}
}
