package console

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Only the in-process read transport is installed. A create grant cannot
// be used to satisfy the import contract.
func TestReadOnlyTrackerImport(t *testing.T) {
	for _, provider := range []string{"github", "jira", "linear"} {
		t.Run(provider, func(t *testing.T) {
			a := setup(t)
			u := a.person("creator", true)
			outsider := a.person("visitor", false)
			w, p, base := u.project()
			cfg, d, _ := example(t)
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
			old := u.call(200, path+"/preview", v)
			if old["execution_authorized"] != false || old["tracker_write"] != false || old["title"] != nil {
				t.Fatal("preview authority")
			}
			next := read()
			stale := maps.Clone(v)
			stale["preview_digest"], stale["accepted"] = old["preview_digest"], true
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
			f.updated, f.title = "2026-01-02T00:00:00Z", "New scope"
			changed := read()
			if changed["change"] == nil || changed["change"].(object)["sequence"] != float64(1) {
				t.Fatal("lost external review")
			}
			if again := read(); again["change"].(object)["id"] != changed["change"].(object)["id"] {
				t.Fatal("duplicated change")
			}
			if err := os.Remove(filepath.Join(a.bindings.path, g.Read)); err != nil {
				t.Fatal(err)
			}
			u.call(422, path+"/preview", object{"expected_version": 1, "probe_id": probe, "sync_id": next["observed_in"], "id": next["id"], "observed_revision": next["revision"], "draft": d})
			after := u.call(200, route, nil)
			if after["ticket"].(object)["revision_digest"] != ticket["revision_digest"] || f.writes != 0 {
				t.Fatal("source silently rewrote the ticket")
			}
		})
	}
}
