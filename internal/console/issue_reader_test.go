package console

import (
	"net/http"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/tracker"
)

func testLimit(now int64) *tracker.GitHubIssueLimit {
	return &tracker.GitHubIssueLimit{OwnerID: 42, Number: 9, ID: 551, Issued: now, Until: now + 1800}
}

func TestIssueGrantExpiresAndCannotPublish(t *testing.T) {
	a := setup(t)
	u := a.person("owner", true)
	g, cfg, d, path := ghProject(u)
	now := time.Now().Unix()
	a.s.now = func() time.Time { return time.Unix(now, 0) }
	g.Branch, g.Base, g.Issue = cfg.Branch, cfg.Base, testLimit(now)
	g.Issue.Until = now + 45
	f := &testTracker{t: t, title: "Visible only to the provider", updated: "2026-01-01T00:00:00Z"}
	f.install(a, g)
	other := g
	other.Create, other.Publisher = "publish.ref", 42
	if other.valid() {
		t.Fatal("exact issue grants never publish")
	}
	other = g
	other.Base, other.Branch = "", ""
	if other.valid() {
		t.Fatal("missing pin")
	}
	other = g
	other.Issue = nil
	if other.pin() == g.pin() {
		t.Fatal("reused wider scope")
	}
	probe := u.call(200, path+"/connection", object{"expected_version": 1})["probe_id"]
	link := u.call(200, path+"/connection", nil)
	if link["status"] != "verified" || link["expires"] != float64(now+45) || link["create_configured"] != false || link["issue_number"] != float64(9) {
		t.Fatal("receipt not bound")
	}
	cmd := object{"expected_version": 1, "probe_id": probe, "confirm_read": true}
	u.call(200, path+"/tracker/sync", cmd, "read-one-issue-01")
	u.call(200, path+"/tracker/sync", cmd, "read-one-issue-01")
	page := u.call(200, path+"/tracker/sync", nil)
	if page["import_until"] != float64(now+45) || f.calls != 6 {
		t.Fatal("wrong lifetime or duplicate network call", f.calls)
	}
	first := page["items"].([]any)[0].(object)
	if first["title"] != nil || first["number"] != "9" {
		t.Fatal("private projection")
	}
	v := object{"expected_version": 1, "probe_id": probe, "sync_id": first["observed_in"], "id": first["id"], "observed_revision": first["revision"], "draft": d}
	preview := u.call(200, path+"/tracker/imports/preview", v)
	if preview["expires"] != float64(now+45) {
		t.Fatal("overlong preview")
	}
	now += 45
	v["preview_digest"], v["accepted"] = preview["preview_digest"], true
	u.call(422, path+"/tracker/imports", v)
	u.call(422, path+"/tracker/sync", cmd)
	u.call(422, path+"/connection", object{"expected_version": 1})
	expired := u.call(200, path+"/tracker/sync", nil)
	if expired["status"] != "reader_expired" || len(expired["items"].([]any)) != 0 || f.calls != 6 {
		t.Fatal("read escaped expiry")
	}
}

func TestIssueGrantMidProbeRevocation(t *testing.T) {
	a := setup(t)
	u := a.person("owner", true)
	g, cfg, _, path := ghProject(u)
	now := time.Now().Unix()
	a.s.now = func() time.Time { return time.Unix(now, 0) }
	g.Branch, g.Base, g.Issue = cfg.Branch, cfg.Base, testLimit(now)
	// Expire only the grant, within both session and probe leases.
	g.Issue.Until = now + 12
	f := &testTracker{t: t, updated: "2026-01-01T00:00:00Z"}
	f.install(a, g)
	a.bindings.transport = boundTransport(func(r *http.Request) (*http.Response, error) {
		reply, err := f.RoundTrip(r)
		now = g.Issue.Until
		return reply, err
	})
	// The attempt was committed before I/O. HTTP 200 acknowledges only
	// that attempt. No verified receipt may be recorded after expiry.
	pending := u.request("POST", path+"/connection", object{"expected_version": 1}, "probe-expired-01")
	if pending.Code != 200 || pending.Header().Get("X-Minka-Reconciliation") != "pending" {
		t.Fatal("lost durable attempt")
	}
	replay := u.request("POST", path+"/connection", object{"expected_version": 1}, "probe-expired-01")
	if replay.Code != 200 || replay.Body.String() != pending.Body.String() {
		t.Fatal("changed probe acknowledgement")
	}
	if f.calls != 1 || u.call(200, path+"/connection", nil)["status"] != "reader_expired" {
		t.Fatal("expired reader continued")
	}
}
