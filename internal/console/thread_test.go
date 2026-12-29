package console

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/obahamondev/Minka/internal/domain"
)

func TestPublicTicketThread(t *testing.T) {
	a := setup(t)
	owner, reader := a.person("owner", true), a.person("reviewer", false)
	w, p, base := owner.project()
	cfg, d, _ := example(t)
	path := owner.publish(base, cfg, d)
	info := owner.call(200, path, nil)["ticket"].(object)
	id := info["scope"].(object)["ticket"].(string)
	before := owner.call(200, base+"/snapshot", nil)["cursor"].(string)
	req := owner.call(200, path+"/guidance", object{"revision": 1, "revision_digest": info["revision_digest"], "message": "Explain the intended behavior", "restart_node": "spec"})["request"].(object)
	feedback := object{"subject": req["subject"], "revision": 1, "decision": "answer", "reason": "Clarify the goal", "answer": "Explain the missing input case"}
	owner.call(200, base+"/inbox/"+req["id"].(string)+"/decision", feedback)
	old := path + "/thread?revision=1&at=" + before
	reader.call(404, old, nil)
	owner.call(410, old, nil)
	owner.call(400, path+"/thread?revision=1", nil)
	owner.call(400, old+"&revision=2", nil)
	owner.grant(w, p, "viewer", 0, reader)
	if e := a.s.write(t.Context(), func(tx *sql.Tx) error {
		q := request{tx: tx, w: w, p: p, t: id, now: a.s.now().Unix()}
		q.who.User.ID = owner.id
		for i := 0; i < 32; i++ {
			if e := q.emit(1, "workflow_observed", "spec", "waiting", domain.Key("observation", i)); e != nil {
				return e
			}
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	cursor := reader.call(200, base+"/snapshot", nil)["cursor"].(string)
	link := path + "/thread?revision=1&at=" + cursor
	page := reader.call(200, link, nil)
	if page["through"] != cursor || page["revision_digest"] != info["revision_digest"] || len(page["entries"].([]any)) != 32 {
		t.Fatal("wrong window")
	}
	first := page["entries"].([]any)[0].(object)
	if page["before"] != first["sequence"] {
		t.Fatal("invalid continuation")
	}
	reader.call(410, link+"&before=9999", nil)
	more := reader.call(200, link+fmt.Sprintf("&before=%.0f", page["before"]), nil)
	if more["before"] != float64(0) {
		t.Fatal("undisclosed messages")
	}
	last := float64(0)
	question, answer := false, false
	for _, entry := range more["entries"].([]any) {
		row := entry.(object)
		seq := row["sequence"].(float64)
		if seq <= last || seq >= page["before"].(float64) || row["yours"] == true {
			t.Fatal("overlap or wrong audience")
		}
		last = seq
		switch row["action"] {
		case "review_requested":
			question = row["message"] == "Explain the intended behavior" && row["question"] != nil
		case "review_decided":
			answer = row["message"] == feedback["answer"] && row["reason"] == feedback["reason"] && row["source"] == "creator"
		}
	}
	raw, _ := json.Marshal(more)
	for _, forbidden := range []string{owner.id, reader.id, "proposal", "system_prompt", "password", "tool_arguments", "reasoning", "csrf", "idempotency", "draft_guidance"} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatal("unexpected private field")
		}
	}
	if !question || !answer {
		t.Fatal("missing input or response")
	}
	mine := owner.call(200, link+fmt.Sprintf("&before=%.0f", page["before"]), nil)
	found := false
	for _, message := range mine["entries"].([]any) {
		if draft, ok := message.(object)["draft_guidance"].(object); ok {
			if draft["justification"] != feedback["answer"] || draft["revision_digest"] != info["revision_digest"] || draft["accepted"] != nil || draft["preview_digest"] != nil {
				t.Fatal("unexpected resume draft")
			}
			found = true
		}
	}
	if !found {
		t.Fatal("missing creator-only draft")
	}
	owner.grant(w, p, "remove", 1, reader)
	reader.call(404, link, nil)
}
