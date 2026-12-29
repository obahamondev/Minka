package console

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Revoke authority after the first upstream HTTP response, while the same
// committed sync command still has more network requests to make.
func TestTrackerMidflightRevocationStopsNextRequest(t *testing.T) {
	for _, cause := range []string{"logout", "role", "reference", "rotation", "lease"} {
		t.Run(cause, func(t *testing.T) {
			a := setup(t)
			owner := a.person("owner", true)
			actor := a.person("editor", false)
			g, cfg, _, path := ghProject(owner)
			owner.grant(g.Workspace, g.Project, "editor", 0, actor)
			g.Actor = actor.id
			b := installGrants(t, g)
			a.bindings = b
			now := a.s.now()
			a.s.now = func() time.Time { return now }
			b.transport = boundTransport(func(r *http.Request) (*http.Response, error) { return verifyRead(t, r, cfg) })
			probe := actor.call(200, path+"/connection", object{"expected_version": 1})
			n := 0
			b.transport = boundTransport(func(r *http.Request) (*http.Response, error) {
				n++
				if n > 1 {
					t.Fatal("request escaped after authority changed")
				}
				resp, e := verifyRead(t, r, cfg)
				switch cause {
				case "logout":
					actor.call(200, api+"/auth/logout", object{})
				case "role":
					owner.grant(g.Workspace, g.Project, "viewer", 1, actor)
				case "reference":
					if err := os.Remove(filepath.Join(b.path, g.Read)); err != nil {
						t.Fatal(err)
					}
				case "rotation":
					if err := os.WriteFile(filepath.Join(b.path, g.Read), []byte("new-test-only"), 0600); err != nil {
						t.Fatal(err)
					}
				case "lease":
					now = now.Add(31 * time.Second)
				}
				return resp, e
			})
			input := object{"expected_version": 1, "probe_id": probe["probe_id"], "confirm_read": true}
			actor.call(200, path+"/tracker/sync", input, "revocation-check")
			var count int
			if err := a.s.db.QueryRow("SELECT COUNT(*) FROM tracker_items").Scan(&count); err != nil || count != 0 || n != 1 {
				t.Fatal("unexpected projection", err, count, n)
			}
		})
	}
}
