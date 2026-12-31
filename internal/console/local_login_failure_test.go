package console

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"github.com/obahamondev/Minka/internal/telemetry"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A correct synthetic password must not be blamed for a lost session write.
func TestPrivateLoginBreakdown(t *testing.T) {
	const sha = "1234567890123456789012345678901234567890"
	for _, tc := range []struct{ stage, ddl string }{
		{"invalid_request", ""},
		{"audit_read", "ALTER TABLE audit RENAME TO test_unavailable_audit"},
		{"account_read", "ALTER TABLE users RENAME TO test_unavailable_users"},
		{"credential_check", ""},
		{"session_commit", "CREATE TRIGGER test_fail BEFORE INSERT ON sessions BEGIN SELECT RAISE(ABORT,'synthetic write interruption'); END"},
		{"success", ""},
		{"unattributed", ""},
	} {
		t.Run(tc.stage, func(t *testing.T) {
			a := setup(t)
			pw := rand.Text()
			const owner = "synthetic-check-owner"
			u, err := a.s.CreateUser(t.Context(), owner, []byte(pw), true)
			if err != nil {
				t.Fatal("setup")
			}
			if err := a.s.Revoke(t.Context(), u.Name); err != nil {
				t.Fatal("revoke")
			}
			if tc.ddl != "" {
				if _, e := a.s.db.Exec(tc.ddl); e != nil {
					t.Fatal("fixture setup")
				}
			}
			var log bytes.Buffer
			sample, err := telemetry.Observe(&log, sha)
			if err != nil {
				t.Fatal(err)
			}
			a.capture = sample.Handler(a.Server)
			body := object{"name": owner, "password": pw}
			if tc.stage == "invalid_request" {
				body["extra"] = true
			}
			if tc.stage == "credential_check" {
				body["password"] = rand.Text()
			}
			who := client{installation: a}
			var res *httptest.ResponseRecorder
			if tc.stage == "unattributed" {
				res = who.request(http.MethodPost, api+"/auth/logout", object{}, "")
			} else {
				res = who.request(http.MethodPost, api+"/auth/login", body, "")
			}
			if err := sample.Close(); err != nil {
				t.Fatal(err)
			}
			window, err := telemetry.ReadHTTP(bytes.NewReader(log.Bytes()), sha, "")
			if err != nil {
				t.Fatal(err)
			}
			rep, err := window.Report(nil)
			if err != nil {
				t.Fatal(err)
			}
			var spans bytes.Buffer
			if err := window.WriteOTLP(&spans); err != nil {
				t.Fatal(err)
			}
			report, _ := json.Marshal(rep)
			for _, s := range []string{pw, owner, u.ID, "synthetic write interruption"} {
				if strings.Contains(log.String()+spans.String()+string(report), s) {
					t.Fatal("input or raw error leaked")
				}
			}
			if tc.stage == "unattributed" {
				if res.Code != 401 || rep.Denied != 1 || len(rep.LocalLoginFailures) != 0 {
					t.Fatal("invented cause")
				}
				return
			}
			if tc.stage == "success" {
				if res.Code != 200 || len(rep.LocalLoginFailures) != 0 || bytes.Contains(report, []byte("local_login_failures")) {
					t.Fatal("success mislabeled")
				}
				return
			}
			if res.Code != 401 || len(res.Result().Cookies()) != 0 || rep.Denied != 1 || len(rep.LocalLoginFailures) != 1 || rep.LocalLoginFailures[tc.stage] != 1 {
				t.Fatalf("status=%d stages=%v", res.Code, rep.LocalLoginFailures)
			}
			var denial object
			if json.Unmarshal(res.Body.Bytes(), &denial) != nil || len(denial) != 3 || denial["code"] != "authentication_required" || denial["message"] != "Unauthorized" || denial["request_id"] == nil {
				t.Fatal("different public error")
			}
			if strings.Contains(spans.String(), tc.stage) || strings.Contains(log.String(), tc.stage) {
				t.Fatal("diagnostic outside local report")
			}
			var count int
			if err := a.s.db.QueryRow("SELECT count(*) FROM sessions").Scan(&count); err != nil || count != 0 {
				t.Fatal("denied session")
			}
		})
	}
}
