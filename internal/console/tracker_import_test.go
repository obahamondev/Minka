package console

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func hasRefreshBarrier(view object) bool {
	for _, label := range view["blockers"].([]any) {
		if label == "tracker_refresh_required" {
			return true
		}
	}
	return false
}

// Only the in-process read transport is installed. A create grant cannot
// be used to satisfy the import contract.
func TestReadOnlyTrackerImport(t *testing.T) {
	for _, provider := range []string{"github", "jira", "linear"} {
		t.Run(provider, func(t *testing.T) {
			a := setup(t)
			u := a.person("creator", true)
			outsider := a.person("visitor", false)
			w, p, base := u.project()
			cfg, d, design := example(t)
			g := trackerGrant{Workspace: w, Project: p, Actor: u.id, Provider: provider, Alias: "source", Scope: cfg.Repository, Resource: "73", Repository: cfg.Repository, Branch: cfg.Branch, Base: cfg.Base, Revision: 1, Read: "reader.ref"}
			f := &testTracker{t: t, title: "Private issue title", body: "Private source description", updated: "2026-01-01T00:00:00Z"}
			switch provider {
			case "jira":
				g.Scope, g.Tenant, g.Board = "DEV", "example", "18"
				f.body = object{"type": "doc", "version": 1, "content": []object{{"type": "paragraph", "content": []object{{"type": "text", "text": "Private source description"}}}}}
			case "linear":
				g.Scope, g.Resource, g.LinearProject = "team-7", "team-7", "product-1"
			}
			f.install(a, g)
			cfg.Tracker, cfg.Scope, cfg.Binding = g.Provider, g.Scope, g.Alias
			u.call(200, base+"/configure", object{"config": cfg, "expected_version": 0})
			probe := u.call(200, base+"/connection", object{"expected_version": 1})["probe_id"]
			if u.call(200, base+"/connection", nil)["create_configured"] != false {
				t.Fatal("unexpected publisher")
			}
			read := func() object {
				t.Helper()
				u.call(200, base+"/tracker/sync", object{"expected_version": 1, "probe_id": probe, "confirm_read": true})
				page := u.call(200, base+"/tracker/sync", nil)
				items := page["items"].([]any)
				if page["status"] != "synced" || len(items) != 1 || items[0].(object)["observed_in"] != page["sync_id"] {
					t.Fatal("read unavailable", page["status"])
				}
				return items[0].(object)
			}
			first := read()
			path := base + "/tracker/imports"
			v := object{"expected_version": 1, "probe_id": probe, "sync_id": first["observed_in"], "id": first["id"], "observed_revision": first["revision"], "draft": d}
			outsider.call(404, path+"/preview", v)
			u.grant(w, p, "editor", 0, outsider)
			outsider.call(422, path+"/preview", v)
			u.call(403, path, v)
			// A nearly expired poll cannot acquire a new lifetime via preview.
			observed := time.Now().Unix() - previewLifetime + 40
			agePage := func(at int64) {
				t.Helper()
				if _, err := a.s.db.Exec("UPDATE tracker_polls SET updated=? WHERE workspace=? AND project=? AND attempt=?", at, w, p, first["observed_in"]); err != nil {
					t.Fatal(err)
				}
			}
			agePage(observed)
			old := u.call(200, path+"/preview", v)
			if old["expires"] != float64(observed+previewLifetime) {
				t.Fatal("preview outlives provider observation")
			}
			if old["execution_authorized"] != false || old["tracker_write"] != false || old["title"] != nil {
				t.Fatal("preview authority")
			}
			stale := maps.Clone(v)
			stale["preview_digest"], stale["accepted"] = old["preview_digest"], true
			agePage(observed - 40)
			u.call(409, path, stale)
			u.call(409, path+"/preview", v)
			next := read()
			u.call(409, path, stale)
			v["sync_id"] = next["observed_in"]
			before := f.calls
			current := u.call(200, path+"/preview", v)
			v["preview_digest"], v["accepted"] = current["preview_digest"], true
			tampered := maps.Clone(v)
			edit := d
			edit.Context = "Another instruction"
			tampered["draft"] = edit
			u.call(409, path, tampered)
			ok := u.call(200, path, v, "only-import")
			if u.call(200, path, v, "only-import")["ticket"] != ok["ticket"] || ok["tracker_write"] != false || ok["execution_authorized"] != false {
				t.Fatal("duplicate import")
			}
			u.call(409, path, v)
			route := base + "/tickets/" + ok["ticket"].(string)
			view := u.call(200, route, nil)
			ticket := view["ticket"].(object)
			if view["tracker_sync"] != "read_import" || view["issue_url"] != next["url"] || ticket["import"].(object)["observed_revision"] != next["revision"] || ticket["run_id"] == nil || view["worker_authorized"] != false {
				t.Fatal("source binding", view["tracker_sync"])
			}
			raw, _ := json.Marshal(view)
			if strings.Contains(string(raw), "Private source") || strings.Contains(string(raw), "Private issue") {
				t.Fatal("raw remote content admitted")
			}
			u.call(403, route+"/publish", object{"revision_digest": ticket["revision_digest"], "publish_issue": true})
			u.call(403, route+"/sync", object{"revision_digest": ticket["revision_digest"]})
			if f.calls != before || f.writes != 0 {
				t.Fatal("import contacted provider")
			}
			if s := read(); s["ticket"] != ok["ticket"] || s["change"] != nil {
				t.Fatal("unchanged observation remapped")
			}
			u.grant(w, p, "admin", 1, outsider)
			if provider == "github" {
				design.Project = p
				req := u.call(200, route+"/designs", object{"origin": "manual", "revision": 1, "revision_digest": ticket["revision_digest"], "policy_digest": view["plan"].(object)["digest"], "design": design})
				outsider.call(200, base+"/inbox/"+req["id"].(string)+"/decision", object{"revision": 1, "decision": "approve", "subject": req["subject"], "reason": "Independent review of the original package", "manifest_digest": req["proposal"].(object)["manifest_digest"]})
			}
			f.updated, f.title = "2026-01-02T00:00:00Z", "New scope"
			changed := read()
			if changed["change"] == nil || changed["change"].(object)["sequence"] != float64(1) {
				t.Fatal("lost external review")
			}
			if again := read(); again["change"].(object)["id"] != changed["change"].(object)["id"] {
				t.Fatal("duplicated change")
			}
			if current := u.call(200, route, nil); current["ticket"].(object)["revision_digest"] != ticket["revision_digest"] || current["tracker_change"] == nil {
				t.Fatal("source was silently applied or missing pending review")
			}
			replacement := d
			replacement.Criteria = append([]string{}, d.Criteria...)
			replacement.Criteria[1] = "Missing item returns an explicit error"
			request := func(item object) (string, object) {
				t.Helper()
				prev := object{"revision": 1, "revision_digest": ticket["revision_digest"], "message": "Use explicit missing-item errors", "justification": "Align the local criteria with the reviewed observation", "restart_node": "intake", "tracker_change": object{"change_id": item["change"].(object)["id"], "draft": replacement}}
				outsider.call(403, route+"/guidance/preview", prev)
				if provider == "github" {
					if u.call(200, route+"/guidance/preview", prev)["next"] != "provide_design" {
						t.Fatal("ignored prior design")
					}
					design.Revision = "r2"
					design.Decision = "Review explicit missing item handling."
					design.Criteria[1].Expected = replacement.Criteria[1]
					design.Review.Overview.Journeys[0].Output = "Explicit error on a missing item"
					raw, err := json.Marshal(design)
					if err != nil {
						t.Fatal(err)
					}
					prev["proposed_design_json"] = string(raw)
					duplicate := maps.Clone(prev)
					duplicate["proposed_design_json"] = strings.Replace(string(raw), "{", "{\"revision\":\"r1\",\"revision\":\"r2\",", 1)
					u.call(400, route+"/guidance/preview", duplicate)
					mixed := maps.Clone(prev)
					mixed["proposed_design"] = design
					u.call(400, route+"/guidance/preview", mixed)
				}
				confirm := u.acceptChange(route, prev)
				if provider == "github" {
					changed := maps.Clone(confirm)
					changed["proposed_design_json"] = confirm["proposed_design_json"].(string) + "\n"
					u.call(409, route+"/guidance", changed)
				}
				req := u.call(200, route+"/guidance", confirm)["request"].(object)
				decision := base + "/inbox/" + req["id"].(string) + "/decision"
				body := object{"revision": 1, "subject": req["subject"], "decision": "approve", "reason": "The review matches the new scope"}
				if provider == "github" {
					body["manifest_digest"] = req["proposal"].(object)["package"].(object)["manifest_digest"]
				}
				u.call(403, decision, body)
				return decision, body
			}
			oldRequest, oldDecision := request(changed)
			f.updated, f.title = "2026-01-03T00:00:00Z", "An intervening edit"
			latest := read()
			outsider.call(409, oldRequest, oldDecision)
			endpoint, body := request(latest)
			if provider == "github" {
				wrong := maps.Clone(body)
				wrong["manifest_digest"] = view["ticket"].(object)["revision_digest"]
				outsider.call(409, endpoint, wrong)
			}
			calls := f.calls
			result := outsider.call(200, endpoint, body, "source-review")
			if result["revision"] != float64(2) || result["execution_authorized"] != false || f.calls != calls {
				t.Fatal("review side effects")
			}
			outsider.call(200, endpoint, body, "source-review")
			head := u.call(200, route, nil)
			if head["tracker_sync"] != "read_revision" || head["tracker_change"] != nil || head["issue_url"] != view["issue_url"] || head["ticket"].(object)["run_id"] == ticket["run_id"] || head["ticket"].(object)["import"].(object)["observed_revision"] != latest["revision"] {
				t.Fatal("missing approved link or materialized successor")
			}
			if provider == "github" && head["review"].(object)["manifest"] != body["manifest_digest"] {
				t.Fatal("wrong replacement design")
			}
			if observation := read(); observation["change"] != nil || observation["ticket"] != ok["ticket"] {
				t.Fatal("reviewed change proposed twice")
			}
			f.updated, f.title = "2026-01-04T00:00:00Z", "New edit on second revision"
			if nextChange := read()["change"].(object); nextChange["base_revision"] != head["ticket"].(object)["revision_digest"] || nextChange["sequence"] != float64(3) {
				t.Fatal("change did not follow the ticket head")
			}
			if err := os.Remove(filepath.Join(a.bindings.path, g.Read)); err != nil {
				t.Fatal(err)
			}
			u.call(422, path+"/preview", object{"expected_version": 1, "probe_id": probe, "sync_id": next["observed_in"], "id": next["id"], "observed_revision": next["revision"], "draft": d})
			after := u.call(200, route+"?revision=1", nil)
			currentView := u.call(200, route, nil)
			if currentView["tracker_change"] != nil || !hasRefreshBarrier(currentView) || hasRefreshBarrier(after) || hasRefreshBarrier(outsider.call(200, route, nil)) {
				t.Fatal("stale or cross-actor source review")
			}
			firstBinding := ticket["import_reference"]
			nextBinding := head["ticket"].(object)["import_reference"]
			if firstBinding == nil || nextBinding == nil || firstBinding == nextBinding ||
				firstBinding != after["ticket"].(object)["import_reference"] || nextBinding != currentView["ticket"].(object)["import_reference"] {
				t.Fatal("lost or reused issue binding across revisions")
			}
			if after["ticket"].(object)["revision_digest"] != ticket["revision_digest"] || f.writes != 0 {
				t.Fatal("source silently rewrote the ticket")
			}
		})
	}
}
