package console

import (
	"crypto/rand"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestTrackerCursorRecovery(t *testing.T) {
	a := setup(t)
	u := a.person("owner", true)
	g, cfg, _, path := ghProject(u)
	reg := installGrants(t, g)
	a.bindings = reg
	pages := 0
	reg.transport = boundTransport(func(r *http.Request) (*http.Response, error) {
		page := r.URL.Query().Get("page")
		if page == "" {
			return verifyRead(t, r, cfg)
		}
		if r.Method != "GET" || r.URL.Path != "/repos/example/catalog/issues" || r.Header.Get("Authorization") != "Bearer test-read" {
			t.Fatal("unapproved read")
		}
		pages++
		switch pages {
		case 1:
			if page != "1" {
				t.Fatal(page)
			}
			values := []object{{"id": 7, "number": 9, "title": "Internal title", "state": "open", "repository_url": "https://api.github.com/repos/example/catalog", "html_url": "https://github.com/example/catalog/issues/9", "updated_at": "2026-01-01T00:00:00Z"}}
			for range 49 {
				values = append(values, object{"pull_request": object{}})
			}
			body, _ := json.Marshal(values)
			return boundReply(200, string(body))
		case 2, 3:
			if page != "2" {
				t.Fatal("lost page cursor")
			}
			if pages == 2 {
				return boundReply(503, "{}")
			}
			return boundReply(200, "[]")
		}
		t.Fatal("unexpected provider request")
		return nil, nil
	})
	probe := u.call(200, path+"/connection", object{"expected_version": 1})
	in := object{"expected_version": 1, "probe_id": probe["probe_id"], "confirm_read": true}
	sync := path + "/tracker/sync"
	first := u.call(200, sync, in, "first-read")
	if u.call(200, sync, nil)["more"] != true {
		t.Fatal("cursor missing")
	}
	if err := a.s.Close(); err != nil {
		t.Fatal(err)
	}
	a.open()
	a.bindings = reg
	if u.call(200, sync, in, "first-read")["sync_id"] != first["sync_id"] || pages != 1 {
		t.Fatal("replayed provider read")
	}
	u.call(200, sync, in)
	if v := u.call(200, sync, nil); v["status"] != "unavailable" || v["more"] != true {
		t.Fatal("failed page advanced")
	}
	u.call(200, sync, in)
	v := u.call(200, sync, nil)
	if v["more"] != false || v["status"] != "synced" || len(v["items"].([]any)) != 1 || v["items"].([]any)[0].(object)["title"] != nil {
		t.Fatal("projection or title policy", v)
	}
	if err := os.Remove(filepath.Join(reg.path, g.Read)); err != nil {
		t.Fatal(err)
	}
	if v = u.call(200, sync, nil); v["status"] != "check_access" || len(v["items"].([]any)) != 0 {
		t.Fatal("stale view after revocation")
	}
	u.call(422, sync, in)
	if pages != 3 {
		t.Fatal("unexpected refetch")
	}
}

func TestNoCrossSiteAlias(t *testing.T) {
	actor := trackerGrant{Workspace: rand.Text(), Project: rand.Text(), Actor: rand.Text(), Alias: "queue", Provider: "jira", Tenant: "one", Scope: "DEV", Resource: "42", Read: "one.ref", Revision: 1}
	b := installGrants(t, actor)
	other := actor
	other.Actor, other.Read, other.Tenant = rand.Text(), "two.ref", "two"
	data, _ := json.Marshal([]trackerGrant{actor, other})
	if err := os.WriteFile(filepath.Join(b.path, "bindings.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenTrackerBindings(b.path); err == nil {
		t.Fatal("same project alias switched Jira sites across actors")
	}
}
