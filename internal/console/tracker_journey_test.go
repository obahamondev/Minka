package console

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// An in-process provider. The control API still uses the real TLS-origin,
// session, CSRF, idempotency, SQLite, broker and admission paths.
type testTracker struct {
	t                          *testing.T
	g                          trackerGrant
	read, write                string
	calls, writes              int
	title, updated             string
	body                       any
	lost, limited, wrongTarget bool
	ready                      bool
}

func (f *testTracker) RoundTrip(r *http.Request) (*http.Response, error) {
	f.t.Helper()
	f.calls++
	g := f.g
	headers := r.Header
	key := f.read
	rec := httptest.NewRecorder()
	rec.Header().Set("Content-Type", "application/json")
	result := func(status int, payload any) (*http.Response, error) {
		f.t.Helper()
		if r.URL.Scheme != "https" || headers.Get("Authorization") != key {
			f.t.Fatal("incorrect channel or credential")
		}
		rec.WriteHeader(status)
		if e := json.NewEncoder(rec).Encode(payload); e != nil {
			f.t.Fatal(e)
		}
		return rec.Result(), nil
	}
	var body object
	if r.Method == "POST" && json.NewDecoder(r.Body).Decode(&body) != nil {
		f.t.Fatal("missing JSON")
	}
	if f.limited {
		rec.Header().Set("Retry-After", "90")
		if g.Provider == "linear" {
			return result(200, object{"errors": []object{{"extensions": object{"code": "RATELIMITED"}}}})
		}
		return result(429, object{})
	}
	created := func(code int, payload any) (*http.Response, error) {
		f.t.Helper()
		if f.title == "" || f.body == nil {
			f.t.Fatal("missing issue payload")
		}
		f.writes++
		if f.writes != 1 {
			f.t.Fatal("duplicate issue write")
		}
		resp, e := result(code, payload)
		if f.lost {
			resp.Body.Close()
			return nil, errors.New("reply unavailable")
		}
		return resp, e
	}
	switch g.Provider {
	case "github":
		if r.URL.Host != "api.github.com" {
			f.t.Fatal("unexpected host")
		}
		base := "/repos/" + g.Scope
		issue := object{"id": 551, "number": 9, "state": "open", "repository_url": "https://api.github.com" + base, "html_url": "https://github.com/" + g.Scope + "/issues/9", "user": object{"id": g.Publisher}, "updated_at": f.updated, "title": f.title, "body": f.body, "issue_dependencies_summary": object{"blocked_by": 0}}
		if f.ready {
			issue["labels"] = []object{{"name": g.binding().Ready}}
		}
		switch r.Method + " " + r.URL.RequestURI() {
		case "GET " + base:
			return result(200, object{"id": 73, "full_name": g.Scope, "has_issues": true, "owner": object{"id": 42}, "private": true})
		case "GET " + base + "/issues/9":
			if g.Issue == nil {
				f.t.Fatal("unregistered direct read")
			}
			return result(200, issue)
		case "GET " + base + "/issues?state=all&per_page=1":
			return result(200, []object{})
		case "GET " + base + "/git/ref/heads/main":
			return result(200, object{"ref": "refs/heads/main", "object": object{"type": "commit", "sha": g.Base}})
		case "GET /user":
			key = f.write
			return result(200, object{"id": g.Publisher})
		case "POST " + base + "/issues":
			key = f.write
			f.title, f.body = body["title"].(string), body["body"]
			issue["title"], issue["body"] = f.title, f.body
			return created(201, issue)
		case "GET " + base + "/issues?state=all&sort=updated&direction=desc&per_page=50&page=1":
			if f.wrongTarget {
				issue["repository_url"] = "https://api.github.com/repos/example/other"
			}
			return result(200, []object{issue})
		}
	case "jira":
		if r.URL.Host != "example.atlassian.net" {
			f.t.Fatal("unexpected host")
		}
		api := "/rest/api/3"
		kind := object{"id": g.IssueType}
		proj := object{"key": g.Scope, "id": g.Resource}
		who := object{"accountId": g.Subject, "active": true}
		allowed := object{"havePermission": true}
		issue := object{"id": "551", "key": "DEV-9", "fields": object{"summary": f.title, "description": f.body, "project": proj, "creator": who, "issuetype": kind, "updated": f.updated, "status": object{"id": "17", "statusCategory": object{"key": "new"}}, "issuelinks": []object{}}}
		switch r.Method + " " + r.URL.RequestURI() {
		case "GET " + api + "/project/DEV":
			return result(200, proj)
		case "GET " + api + "/mypermissions?projectId=73&permissions=BROWSE_PROJECTS":
			return result(200, object{"permissions": object{"BROWSE_PROJECTS": allowed}})
		case "GET /rest/agile/1.0/board/18":
			return result(200, object{"id": 18, "location": object{"projectKey": g.Scope, "projectId": 73}})
		case "GET " + api + "/myself":
			key = f.write
			return result(200, who)
		case "GET " + api + "/project/DEV?expand=issueTypes":
			key = f.write
			proj["issueTypes"] = []object{kind}
			return result(200, proj)
		case "GET " + api + "/mypermissions?projectId=73&permissions=BROWSE_PROJECTS,CREATE_ISSUES":
			key = f.write
			return result(200, object{"permissions": object{"BROWSE_PROJECTS": allowed, "CREATE_ISSUES": allowed}})
		case "POST " + api + "/issue":
			key = f.write
			fields := body["fields"].(object)
			if fields["project"].(object)["id"] != g.Resource || fields["issuetype"].(object)["id"] != g.IssueType || len(fields) != 4 {
				f.t.Fatal("wrong Jira project or type")
			}
			f.title, f.body = fields["summary"].(string), fields["description"]
			return created(201, object{"id": "551", "key": "DEV-9", "self": "https://example.atlassian.net/rest/api/3/issue/551"})
		case "GET " + api + "/issue/551?fields=project,summary,description,status,issuetype,creator,issuelinks":
			return result(200, issue)
		case "POST " + api + "/search/jql":
			if body["jql"] != "project = DEV ORDER BY created DESC" {
				f.t.Fatal("unscoped JQL")
			}
			return result(200, object{"issues": []object{issue}, "isLast": true})
		}
		if r.Method == "GET" && r.URL.Path == "/rest/software/1.0/board/18/issue" && r.URL.Query().Get("jql") == "project = DEV ORDER BY updated DESC" {
			if f.wrongTarget {
				proj["id"] = "999"
			}
			return result(200, object{"issues": []object{issue}, "isLast": true})
		}
	case "linear":
		if r.Method != "POST" || r.URL.String() != "https://api.linear.app/graphql" {
			f.t.Fatal("unexpected Linear request")
		}
		query := body["query"].(string)
		vars := body["variables"].(object)
		team := object{"id": g.Scope}
		proj := object{"id": g.LinearProject, "teams": object{"nodes": []object{team}}}
		who := object{"id": g.Subject, "active": true}
		issue := object{"id": "external-551", "identifier": "DEV-9", "title": f.title, "description": f.body, "creator": who, "team": team, "project": proj,
			"url": "https://linear.app/demo/issue/DEV-9/sensitive-title", "updatedAt": f.updated, "state": object{"id": "ready", "type": "unstarted"}, "inverseRelations": object{"nodes": []object{}, "pageInfo": object{"hasNextPage": false}}}
		switch {
		case strings.HasPrefix(query, "query ValidateTeam(") && vars["id"] == g.Scope:
			team["issues"] = object{"nodes": []object{}}
			return result(200, object{"data": object{"team": team}})
		case strings.HasPrefix(query, "query ValidateProject(") && vars["project"] == g.LinearProject:
			return result(200, object{"data": object{"project": proj}})
		case strings.HasPrefix(query, "query CheckPublisher(") && vars["project"] == g.LinearProject:
			key = f.write
			return result(200, object{"data": object{"viewer": who, "project": proj}})
		case strings.HasPrefix(query, "mutation Publish("):
			key = f.write
			data := vars["input"].(object)
			if data["teamId"] != g.Scope || data["projectId"] != g.LinearProject || len(data) != 4 {
				f.t.Fatal("wrong team or project")
			}
			f.title, f.body = data["title"].(string), data["description"]
			return created(200, object{"data": object{"issueCreate": object{"success": true, "issue": object{"id": "external-551"}}}})
		case strings.HasPrefix(query, "query ReadReceipt(") && vars["id"] == "external-551":
			return result(200, object{"data": object{"issue": issue}})
		case strings.HasPrefix(query, "query Poll(") && strings.Contains(query, "project:{id:{eq:$project}}") && vars["team"] == g.Scope && vars["project"] == g.LinearProject:
			if f.wrongTarget {
				proj["id"] = "other"
			}
			return result(200, object{"data": object{"issues": object{"nodes": []object{issue}, "pageInfo": object{"hasNextPage": false}}}})
		}
	}
	f.t.Fatal("unexpected provider operation", r.Method, r.URL.Path)
	return nil, errors.New("unexpected provider operation")
}

func (f *testTracker) install(a *installation, g trackerGrant) {
	f.t.Helper()
	f.g = g
	a.bindings = installGrants(f.t, g)
	f.read, f.write = "test-read", "test-create"
	switch g.Provider {
	case "github":
		if g.Issue != nil {
			f.read = "github_" + "pat_" + f.read
			if err := os.WriteFile(filepath.Join(a.bindings.path, g.Read), []byte(f.read), 0600); err != nil {
				f.t.Fatal(err)
			}
		}
		f.read, f.write = "Bearer "+f.read, "Bearer "+f.write
	case "jira":
		basic := func(file, sample string) string {
			value := base64.StdEncoding.EncodeToString([]byte("service@example.invalid:" + sample))
			if err := os.WriteFile(filepath.Join(a.bindings.path, file), []byte(value), 0600); err != nil {
				f.t.Fatal(err)
			}
			return "Basic " + value
		}
		f.read = basic(g.Read, f.read)
		if g.Create != "" {
			f.write = basic(g.Create, f.write)
		}
	}
	a.bindings.transport = f
}

func TestTrackerProviderJourney(t *testing.T) {
	for _, provider := range []string{"github", "jira", "linear"} {
		t.Run(provider, func(t *testing.T) {
			a := setup(t)
			u := a.person("owner", true)
			w, p, path := u.project()
			cfg, d, _ := example(t)
			g := trackerGrant{Workspace: w, Project: p, Actor: u.id, Provider: provider, Alias: "issues", Scope: cfg.Repository,
				Resource: "73", Repository: cfg.Repository, Branch: cfg.Branch, Base: cfg.Base, Revision: 1, Read: "reader.ref", Create: "publisher.ref", ShowTitles: true}
			switch provider {
			case "github":
				g.Publisher = 42
			case "jira":
				g.Scope, g.Tenant, g.Subject, g.IssueType, g.Board = "DEV", "example", "svc:42", "101", "18"
			case "linear":
				g.Scope, g.Resource, g.Subject, g.LinearProject = "team-7", "team-7", "bot-42", "product-1"
			}
			f := &testTracker{t: t, updated: "2026-01-01T00:00:00Z", lost: provider == "jira"}
			f.install(a, g)
			editor := a.person("colleague", false)
			u.grant(w, p, "editor", 0, editor)
			if len(editor.call(200, path+"/tracker/bindings", nil)["bindings"].([]any)) != 0 {
				t.Fatal("cross-actor binding disclosure")
			}
			catalog := u.call(200, path+"/tracker/bindings", nil)["bindings"].([]any)
			options, _ := json.Marshal(catalog)
			if len(catalog) != 1 || catalog[0].(object)["base_sha"] != cfg.Base || strings.Contains(string(options), ".ref") || f.calls != 0 {
				t.Fatal("binding options")
			}
			status := catalog[0].(object)["setup"].(object)
			if status["provider"] != provider || status["read"] != "metadata_checked" || status["create"] != "metadata_checked" || status["repository_pinned"] != true {
				t.Fatal("unscoped reference result")
			}
			ref := filepath.Join(a.bindings.path, g.Create)
			if err := os.Chmod(ref, 0644); err != nil {
				t.Fatal(err)
			}
			withdrawn := u.call(200, path+"/tracker/bindings", nil)["bindings"].([]any)[0].(object)["setup"].(object)
			if withdrawn["create"] != "reference_unavailable" || withdrawn["read"] != "metadata_checked" || f.calls != 0 {
				t.Fatal("publisher revocation changed reader or contacted provider")
			}
			if err := os.Chmod(ref, 0600); err != nil {
				t.Fatal(err)
			}
			cfg.Tracker, cfg.Scope, cfg.Binding = provider, g.Scope, g.Alias
			u.call(200, path+"/configure", object{"config": cfg, "expected_version": 0})
			read := object{"expected_version": 1}
			u.call(200, path+"/connection", read)
			link := u.call(200, path+"/connection", nil)
			if link["status"] != "verified" || link["create_configured"] != true || link["verified"].(object)["resource_id"] != g.Resource {
				t.Fatal("probe", link["status"])
			}
			before := f.calls
			u.call(403, path+"/tickets/preview", object{"expected_version": 1, "draft": d})
			preview := u.call(200, path+"/tickets/preview", object{"expected_version": 1, "draft": d, "publish_issue": true})
			if u.call(200, path+"/tickets/preview", nil)["digest"] != preview["digest"] || f.calls != before || f.writes != 0 {
				t.Fatal("preview performed external work")
			}
			editor.call(404, path+"/tickets/preview", nil)
			post := object{"digest": preview["digest"], "publish_issue": true}
			u.call(403, path+"/tickets/confirm", object{"digest": preview["digest"]})
			id := u.call(200, path+"/tickets/confirm", post, "tracked-first")["ticket"].(string)
			route := path + "/tickets/" + id
			u.call(200, path+"/tickets/confirm", post, "tracked-first")
			view := u.call(200, route, nil)
			if f.lost {
				if view["tracker_sync"] != "issue_unknown" || view["issue_url"] != nil {
					t.Fatal("uncertain receipt")
				}
				// The write permission can be revoked while a read-only inspection remains possible.
				if err := os.Remove(filepath.Join(a.bindings.path, g.Create)); err != nil {
					t.Fatal(err)
				}
				u.call(200, route+"/sync", object{"revision_digest": view["ticket"].(object)["revision_digest"]})
				view = u.call(200, route, nil)
			}
			if view["tracker_sync"] != "creation_verified" || view["run_state"] != "queued" || f.writes != 1 || view["worker_authorized"] != false {
				t.Fatal("creation receipt", view["tracker_sync"], view["run_state"])
			}
			syncPath := path + "/tracker/sync"
			consent := object{"expected_version": 1, "confirm_read": true, "probe_id": link["probe_id"]}
			editor.call(422, syncPath, consent)
			u.call(403, syncPath, object{"expected_version": 1, "probe_id": link["probe_id"]})
			u.call(409, syncPath, object{"expected_version": 1, "probe_id": "different", "confirm_read": true})
			readPage := func(key string) object {
				t.Helper()
				r := u.call(200, syncPath, consent, key)
				before := f.calls
				if u.call(200, syncPath, consent, key)["sync_id"] != r["sync_id"] || f.calls != before {
					t.Fatal("duplicate read on replay")
				}
				return u.call(200, syncPath, nil)
			}
			first := readPage("read-page-1")
			if first["status"] != "synced" || len(first["items"].([]any)) != 1 {
				t.Fatal("read", first)
			}
			s := first["items"].([]any)[0].(object)
			if s["title"] != d.Title || s["change"] != nil || s["ticket"] != id || s["url"] != view["issue_url"] || strings.Contains(s["url"].(string), "sensitive-title") {
				t.Fatal("mapping", s)
			}
			f.title, f.updated = "New request", "2026-01-03T00:00:00Z"
			second := readPage("read-page-2")["items"].([]any)[0].(object)
			if second["change"].(object)["status"] != "review_required" || second["change"].(object)["sequence"] != float64(1) {
				t.Fatal("missing review")
			}
			f.title, f.updated = "Stale request", "2026-01-02T00:00:00Z"
			if readPage("read-page-3")["items"].([]any)[0].(object)["revision"] != second["revision"] {
				t.Fatal("out-of-order update")
			}
			f.title, f.updated = "Conflict", "2026-01-03T00:00:00Z"
			if readPage("read-page-4")["status"] != "revision_conflict" {
				t.Fatal("conflicting timestamp superseded known revision")
			}
			f.title, f.updated = "contact@example.invalid", "2026-01-04T00:00:00Z"
			s = readPage("read-page-5")["items"].([]any)[0].(object)
			if s["title"] != nil || s["change"].(object)["sequence"] != float64(2) {
				t.Fatal("private title or wrong sequence")
			}
			if u.call(200, route, nil)["ticket"].(object)["revision_digest"] != view["ticket"].(object)["revision_digest"] || f.writes != 1 {
				t.Fatal("poll mutated approved ticket")
			}
			if len(editor.call(200, syncPath, nil)["items"].([]any)) != 0 {
				t.Fatal("transferred grant")
			}
			f.limited = true
			if readPage("read-page-6")["status"] != "rate_limited" {
				t.Fatal("rate ignored")
			}
			before = f.calls
			u.call(429, path+"/connection", read)
			u.call(429, syncPath, consent)
			if f.calls != before {
				t.Fatal("retried during cooldown")
			}
			f.limited = false
			now := time.Now().Add(100 * time.Second)
			a.s.now = func() time.Time { return now }
			consent["probe_id"] = u.call(200, path+"/connection", read)["probe_id"]
			f.wrongTarget = true
			denied := readPage("read-page-7")
			if denied["status"] != "check_access" || len(denied["items"].([]any)) != 0 || f.writes != 1 {
				t.Fatal("wrong target accepted", denied)
			}
		})
	}
}
