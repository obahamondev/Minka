package portable_test

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/obahamondev/Minka/internal/catalogwork"
	"github.com/obahamondev/Minka/internal/console"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/loginprovider"
	"github.com/obahamondev/Minka/internal/portable"
)

func TestExportToAuthorizedConsole(t *testing.T) {
	ctx := t.Context()
	x, cp := portable.SyntheticJournal(t)
	db, e := console.Open(ctx, filepath.Join(t.TempDir(), "control"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	const origin = "https://localhost"
	site, e := console.New(db, origin, &loginprovider.Directory{})
	if e != nil {
		t.Fatal(e)
	}
	type obj = map[string]any
	var cookie *http.Cookie
	var csrf string
	call := func(path string, body obj, want int) obj {
		t.Helper()
		method := http.MethodGet
		if body != nil {
			method = http.MethodPost
		}
		raw, _ := json.Marshal(body)
		r := httptest.NewRequest(method, origin+path, bytes.NewReader(raw))
		if cookie != nil {
			r.AddCookie(cookie)
		}
		r.Header.Set("Idempotency-Key", rand.Text())
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-CSRF-Token", csrf)
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		site.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s got %d want %d", path, w.Code, want)
		}
		if want != 200 {
			return nil
		}
		if w.Header().Get("X-Minka-Manifest") == cp.Manifest {
			if w.Body.Len() == 0 || !strings.Contains(w.Header().Get("Content-Security-Policy"), "default-src 'none'") {
				t.Fatal("invalid reader response")
			}
			return nil
		}
		var v obj
		if json.Unmarshal(w.Body.Bytes(), &v) != nil {
			t.Fatal("non-JSON response")
		}
		if path == "/api/v1/auth/login" {
			cookie = w.Result().Cookies()[0]
			csrf = v["csrf"].(string)
		}
		return v
	}
	login := func(name string, first bool) console.User {
		t.Helper()
		password := rand.Text()
		u, e := db.CreateUser(ctx, name, []byte(password), first)
		if e != nil {
			t.Fatal(e)
		}
		cookie = nil
		call("/api/v1/auth/login", obj{"name": name, "password": password}, 200)
		return u
	}
	u := login("owner", true)
	w := call("/api/v1/workspaces", obj{"name": "Pilot"}, 200)["workspace"].(string)
	projects := "/api/v1/workspaces/" + w + "/projects"
	p := call(projects, obj{"name": "Pilot"}, 200)["project"].(string)
	base := projects + "/" + p
	cfg := console.Config{Tracker: "local", Repository: portable.Repository, Branch: "experimental", Base: cp.Base, Model: "synthetic", Target: "local", Build: "go-binary", Approval: "manual", MaxTurns: 2, MaxTokens: 5000, MaxSeconds: 600, Files: []string{"main.go"}, Checks: []string{"build", "qa"}}
	policy := call(base+"/configure", obj{"config": cfg, "expected_version": 0}, 200)["plan"].(obj)["digest"].(string)
	in := console.PilotImport{PilotTarget: console.PilotTarget{Workspace: w, Project: p, Owner: u.ID, Policy: policy}, Ticket: x.Ticket, State: x.State, Request: cp.Request, Manifest: cp.Manifest}
	bad := in
	bad.Owner = rand.Text()
	if _, e = db.ImportPilot(ctx, bad); e == nil {
		t.Fatal("wrong project owner")
	}
	bad = in
	bad.State = ""
	bad.Packet, _ = x.Export(cp.Request, cp.Manifest, in.Pin())
	bad.PacketDigest = domain.Hash(bad.Packet)
	if _, e = db.ImportPilot(ctx, bad); e == nil {
		t.Fatal("transport without CI pins")
	}
	result, e := db.ImportPilot(ctx, in)
	if e != nil || result["changed"] != true {
		t.Fatal("local import", e)
	}
	ticket := result["inspector"].(string)
	snap := call(base+"/snapshot", nil, 200)
	if row := snap["tickets"].([]any)[0].(obj); row["ticket"] != "PILOT-42" || row["phase"] != "implement" || row["read_only"] != true {
		t.Fatal("snapshot")
	}
	replay, e := db.ImportPilot(ctx, in)
	if e != nil || replay["changed"] != false || call(base+"/snapshot", nil, 200)["cursor"] != snap["cursor"] {
		t.Fatal("replay advanced cursor", e)
	}
	if n, e := site.Reconcile(ctx, 10); e != nil || n != 0 {
		t.Fatal("observation dispatched", n, e)
	}
	view := call(ticket, nil, 200)
	if view["worker_authorized"] != false || view["execution"] != "portable_observation" || view["evidence"].(obj)["ci"] != "unverified" || view["usage"].(obj)["settled_usd"] != nil {
		t.Fatal("incorrect authority/cost")
	}
	activity := view["activity"].(string)
	v := call(activity, nil, 200)
	if len(v["attempts"].([]any)) != 2 || len(v["events"].([]any)) != 3 || v["usage"].(obj)["tokens"] != float64(14) {
		t.Fatal("activity metadata")
	}
	reader := view["review"].(obj)["reader"].(string)
	call(reader, nil, 200)
	call(view["review"].(obj)["reader_es"].(string), nil, 200)
	call(ticket+"/guidance", obj{}, 403)
	call(ticket+"/designs", obj{}, 403)
	call(ticket+"/activity?revision=2", nil, 404)
	call(ticket+"/proposals/fake/1/"+cp.Manifest+"/review.html", nil, 404)
	// An otherwise valid destination cannot promote a journal without
	// the independent pilot CI pair. Scope is checked before any network read.
	cfg.Base = strings.Repeat("d", 40)
	cfg.Model = catalogwork.Model
	cfg.Build = "go"
	cfg.Target = "vercel"
	// Pin a real successor through a second, independently authenticated
	// administrator. This project already has an observed pilot ticket.
	ownerCookie, ownerCSRF := cookie, csrf
	login("reviewer", false)
	reviewerCookie, reviewerCSRF := cookie, csrf
	cookie, csrf = ownerCookie, ownerCSRF
	call("/api/v1/workspaces/"+w+"/members", obj{"name": "reviewer", "role": "admin", "expected_version": 0}, 200)
	change := obj{"config": cfg, "expected_version": 1}
	call(base+"/configure", change, 403)
	preview := call(base+"/configure/preview", change, 200)
	impact := preview["impact"].(obj)
	if impact["affected_tickets"] != float64(1) || impact["independent_review"] != true || impact["blocked"] != false {
		t.Fatal("observed pilot omitted from policy impact")
	}
	change["accepted"], change["justification"], change["preview_digest"] = true, "Review the catalog destination", preview["preview_digest"]
	request := call(base+"/configure", change, 200)["request"].(obj)
	pathToDecision := base + "/guardrails/" + request["id"].(string) + "/decision"
	decision := obj{"expected_version": 1, "decision": "approve", "accepted": true, "subject": request["subject"], "reason": "Reviewed the isolated destination and prior observation"}
	call(pathToDecision, decision, 403)
	cookie, csrf = reviewerCookie, reviewerCSRF
	pinned := call(pathToDecision, decision, 200)
	cookie, csrf = ownerCookie, ownerCSRF
	next := pinned["plan"].(obj)["digest"].(string)
	if next != impact["after"].(obj)["digest"] || pinned["execution_authorized"] != false || pinned["worker_authorized"] != false {
		t.Fatal("policy approval changed the reviewed digest or authority")
	}
	path := t.TempDir()
	if e := os.Chmod(path, 0700); e != nil {
		t.Fatal(e)
	}
	input := console.CatalogImport{PilotTarget: in.PilotTarget, State: path, PilotState: x.State, PilotTicket: x.Ticket, ControllerSHA: cfg.Base,
		Request: domain.Key("request"), Manifest: domain.Key("manifest"), Inventory: domain.Key("inventory"), Actions: portable.Actions{SHA: strings.Repeat("c", 40), Run: 1, Attempt: 1}}
	before := call(base+"/snapshot", nil, 200)["cursor"]
	if _, e = db.ImportCatalog(ctx, input); !errors.Is(e, domain.ErrStale) {
		t.Fatal("stale plan", e)
	}
	input.Policy = next
	if _, e = db.ImportCatalog(ctx, input); !errors.Is(e, domain.ErrWait) {
		t.Fatal("pilot without Actions pair", e)
	}
	input.Owner = rand.Text()
	if _, e = db.ImportCatalog(ctx, input); !errors.Is(e, domain.ErrDenied) {
		t.Fatal("wrong owner", e)
	}
	catalog := base + "/tickets/CAT-18"
	call(catalog+"/guidance", obj{}, 403)
	call(catalog+"/designs", obj{}, 403)
	call(catalog, nil, 404)
	if after := call(base+"/snapshot", nil, 200); after["cursor"] != before || len(after["tickets"].([]any)) != 1 {
		t.Fatal("rejected catalog changed project")
	}
	call(reader, nil, 200)
	login("outsider", false)
	for _, route := range []string{base + "/snapshot", ticket, reader, activity, base + "/events?once=1"} {
		call(route, nil, 404)
	}
}
