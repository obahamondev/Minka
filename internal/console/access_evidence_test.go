package console

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/telemetry"
)

func TestPrivateAccessObservationBoundToActorTicketAndWindow(t *testing.T) {
	a := setup(t)
	const commit = "f23b2591e7edfddc815f33e0752f69acc01d5c49"
	var other bytes.Buffer
	o, _ := telemetry.Observe(&other, commit)
	defer o.Close()
	var buf bytes.Buffer
	observer, e := telemetry.Observe(&buf, commit)
	if e != nil {
		t.Fatal(e)
	}
	defer observer.Close()
	a.capture = observer.Handler(a.Server)
	local, pw := linkClient(a, "testoperator", true)
	if a.linkReturn(local.beginLink(pw), "").Code != 303 {
		t.Fatal("link")
	}
	local.call(200, linkConfirmURL, object{"confirmation_id": local.linkStatus()["pending"].(object)["confirmation_id"]})
	local.call(200, api+"/auth/logout", object{})
	u := client{installation: a, id: local.id, name: local.name}
	challenge := u.request("POST", api+"/auth/google/start", object{}, "").Result().Cookies()[0]
	callback := a.linkReturn(challenge, "")
	if callback.Code != 303 {
		t.Fatal("login")
	}
	for _, cookie := range callback.Result().Cookies() {
		if cookie.Name == sid {
			u.token = cookie.Value
		}
	}
	u.csrf = u.call(200, api+"/session", nil)["csrf"].(string)
	rotation := u.request("POST", api+"/auth/renew", object{}, "")
	if rotation.Code != 200 {
		t.Fatal("renew")
	}
	u.token = rotation.Result().Cookies()[0].Value
	u.csrf = u.call(200, api+"/session", nil)["csrf"].(string)
	g, cfg, d, base := ghProject(u)
	source := &testTracker{t: t, title: "Private source title", body: "Private source body", updated: "2026-01-01T00:00:00Z"}
	g.Repository, g.Branch, g.Base = cfg.Repository, cfg.Branch, cfg.Base
	source.install(a, g)
	probe := u.call(200, base+"/connection", object{"expected_version": 1})["probe_id"]
	sync := func() object {
		u.call(200, base+"/tracker/sync", object{"expected_version": 1, "probe_id": probe, "confirm_read": true})
		return u.call(200, base+"/tracker/sync", nil)["items"].([]any)[0].(object)
	}
	first := sync()
	in := object{"expected_version": 1, "probe_id": probe, "sync_id": first["observed_in"], "id": first["id"], "observed_revision": first["revision"], "draft": d}
	v := u.call(200, base+"/tracker/imports/preview", in)
	in["preview_digest"], in["accepted"] = v["preview_digest"], true
	id := u.call(200, base+"/tracker/imports", in)["ticket"].(string)
	source.updated, source.title = "2026-01-01T00:00:01Z", "Private source edit"
	sync()
	u.call(200, api+"/auth/logout", object{})
	if observer.Close() != nil {
		t.Fatal("seal")
	}
	window, e := telemetry.ReadHTTP(bytes.NewReader(buf.Bytes()), commit, "")
	if e != nil {
		t.Fatal(e)
	}
	input := AccessScope{Workspace: g.Workspace, Project: g.Project, Actor: u.id, Ticket: id, Bindings: a.bindings.path, Login: "google"}
	collect := func(s AccessScope, w *telemetry.Window) (AccessEvidence, error) {
		return CollectAccess(t.Context(), a.root, s, w)
	}
	if _, e := collect(input, window); e == nil {
		t.Fatal("live database inspected")
	}
	if e := a.s.Close(); e != nil {
		t.Fatal(e)
	}
	if e := os.Remove(filepath.Join(a.bindings.path, g.Read)); e != nil {
		t.Fatal(e)
	}
	proof, e := collect(input, window)
	if e != nil {
		t.Fatal(e)
	}
	if !domain.Digest(proof.Proof) || proof.LiveVerified || proof.Login == nil || !proof.Login.Linked || proof.Login.Logouts != 1 || proof.Login.Renewals != 1 || proof.Tracker == nil || !proof.Tracker.Probe ||
		!proof.Tracker.ReadBack || proof.Tracker.Action != "read_import" || proof.Tracker.Changes != 1 {
		t.Fatalf("%+v %+v", proof.Login, proof.Tracker)
	}
	data, _ := json.Marshal(proof)
	var otlp bytes.Buffer
	if e := window.WriteOTLP(&otlp); e != nil || strings.Contains(otlp.String(), "observation") {
		t.Fatal("private binding exported")
	}
	for _, word := range []string{u.token, u.csrf, u.id, g.Project, g.Workspace, id, local.name, pw, "Private source", g.Scope, "test-read", "/api/v1/", g.Read} {
		if strings.Contains(string(data)+buf.String()+otlp.String(), word) {
			t.Fatal("sensitive detail")
		}
	}
	for _, field := range []string{"actor", "project", "workspace", "login", "ticket"} {
		bad := input
		switch field {
		case "actor":
			bad.Actor = g.Project
		case "project":
			bad.Project = u.id
		case "workspace":
			bad.Workspace = u.id
		case "login":
			bad.Login = "microsoft"
		case "ticket":
			bad.Ticket = u.id
		}
		if _, e := collect(bad, window); e == nil {
			t.Fatal("wrong scope", field)
		}
	}
	// Equal build, overlapping timestamps, no corresponding response references.
	h := o.Handler(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { r.Pattern = "GET /api/v1/session" }))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/v1/session", nil))
	if o.Close() != nil {
		t.Fatal("seal unrelated")
	}
	wrong, e := telemetry.ReadHTTP(&other, commit, "")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = collect(input, wrong); e == nil {
		t.Fatal("unrelated server evidence")
	}
}
