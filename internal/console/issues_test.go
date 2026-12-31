package console

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/obahamondev/Minka/internal/telemetry"
)

func TestFirstIssueLostAcknowledgement(t *testing.T) {
	a := setup(t)
	u := a.person("owner", true)
	g, cfg, d, path := ghProject(u)
	g.Create, g.Publisher = "issues-create.ref", 42
	a.bindings = installGrants(t, g)
	var posted object
	calls, writes := 0, 0
	a.bindings.transport = boundTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Host != "api.github.com" {
			t.Fatal("unapproved origin")
		}
		switch r.Method + " " + r.URL.RequestURI() {
		case "GET /user":
			if r.Header.Get("Authorization") != "Bearer test-create" {
				t.Fatal("missing publisher")
			}
			return boundReply(200, `{"id":42}`)
		case "POST /repos/example/catalog/issues":
			if r.Header.Get("Authorization") != "Bearer test-create" {
				t.Fatal("wrong grant")
			}
			writes++
			var state string
			if err := a.s.db.QueryRow("SELECT status FROM issue_deliveries WHERE workspace=? AND project=?", g.Workspace, g.Project).Scan(&state); err != nil || state != "reserved" {
				t.Fatal("post before durable reservation", err)
			}
			if json.NewDecoder(r.Body).Decode(&posted) != nil || len(posted) != 2 {
				t.Fatal("payload")
			}
			posted["id"], posted["number"], posted["state"] = 127, 4, "open"
			posted["issue_dependencies_summary"] = object{"blocked_by": 0}
			posted["user"] = object{"id": 42}
			posted["repository_url"] = "https://api.github.com/repos/example/catalog"
			posted["html_url"] = "https://github.com/example/catalog/issues/4"
			return nil, errors.New("lost acknowledgement")
		case "GET /repos/example/catalog/issues?state=all&sort=created&direction=desc&per_page=100&page=1":
			if r.Header.Get("Authorization") != "Bearer test-read" {
				t.Fatal("read used write credentials")
			}
			raw, _ := json.Marshal([]object{posted})
			return boundReply(200, string(raw))
		}
		return verifyRead(t, r, cfg)
	})
	u.call(200, path+"/connection", object{"expected_version": 1})
	preview := path + "/tickets/preview"
	confirm := path + "/tickets/confirm"
	u.call(403, preview, object{"expected_version": 1, "draft": d})
	view := u.call(200, preview, object{"expected_version": 1, "draft": d, "publish_issue": true})
	shown := view["issue"].(map[string]any)
	if shown["repository"] != g.Scope || !strings.Contains(shown["body"].(string), d.content()) || writes != 0 {
		t.Fatal("incorrect preview")
	}
	u.call(403, confirm, object{"digest": view["digest"]})
	request := object{"digest": view["digest"], "publish_issue": true}
	id := u.call(200, confirm, request, "confirm-first")["ticket"].(string)
	if writes != 1 || shown["body"] != posted["body"] || shown["title"] != posted["title"] {
		t.Fatal("did not publish preview once")
	}
	if u.call(200, confirm, request, "confirm-first")["ticket"] != id || u.call(200, confirm, request)["ticket"] != id {
		t.Fatal("confirm replay")
	}
	url := path + "/tickets/" + id
	result := u.call(200, url, nil)
	ticket := result["ticket"].(map[string]any)
	if result["tracker_sync"] != "issue_unknown" || ticket["run_id"] != nil || result["issue_url"] != nil {
		t.Fatal("uncertain receipt presented as verified")
	}
	retry := object{"revision_digest": ticket["revision_digest"], "publish_issue": true}
	u.call(409, url+"/publish", retry)
	before := calls
	reg := a.bindings
	if err := a.s.Close(); err != nil {
		t.Fatal(err)
	}
	a.open()
	a.bindings = reg
	if n, e := a.Reconcile(t.Context(), 32); n != 0 || e != nil || calls != before {
		t.Fatal("startup performed external work")
	}
	// Only observe readback on the restarted controller.
	const observerCommit = "6d65f05f2991fd050cd649c77326cc3b148be9df"
	var buf bytes.Buffer
	o, err := telemetry.Observe(&buf, observerCommit)
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	a.capture = o.Handler(a.Server)
	sync := object{"revision_digest": ticket["revision_digest"]}
	editor := a.person("editor", false)
	u.grant(g.Workspace, g.Project, "editor", 0, editor)
	editor.call(403, url+"/sync", sync)
	u.call(200, url+"/sync", sync, "inspect-first")
	before = calls
	u.call(200, url+"/sync", sync, "inspect-first")
	u.call(200, url+"/sync", sync)
	result = u.call(200, url, nil)
	if result["tracker_sync"] != "creation_verified" || result["issue_url"] != posted["html_url"] || result["run_state"] != "queued" || writes != 1 || before != calls || result["worker_authorized"] != false {
		t.Fatal("did not recover once", writes, result["tracker_sync"], result["run_state"])
	}
	if o.Close() != nil || a.s.Close() != nil {
		t.Fatal("seal proof")
	}
	sample, e := telemetry.ReadHTTP(&buf, observerCommit, "")
	if e != nil {
		t.Fatal(e)
	}
	proof, e := CollectAccess(t.Context(), a.root, AccessScope{Workspace: g.Workspace, Project: g.Project, Actor: u.id, Ticket: id, Bindings: reg.path}, sample)
	if e != nil || proof.LiveVerified || proof.Tracker == nil || proof.Tracker.Action != "verified" || !proof.Tracker.PriorUncertainty || proof.Tracker.Probe || writes != 1 || before != calls {
		t.Fatal("readback evidence mistaken for a fresh provider call", e, proof.Tracker)
	}
}
