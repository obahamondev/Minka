package main

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAccessCheckOffline(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	write := func(file string, value any) string {
		t.Helper()
		b, e := json.Marshal(value)
		if e != nil {
			t.Fatal(e)
		}
		name := filepath.Join(dir, file)
		if e = os.WriteFile(name, b, 0600); e != nil {
			t.Fatal(e)
		}
		return name
	}
	// Invalid as an OAuth secret or tracker credential. The metadata check
	// must stop before resolving private reference contents or making requests.
	ref := func(file string) string {
		path := filepath.Join(dir, file)
		if e := os.WriteFile(path, []byte{0}, 0600); e != nil {
			t.Fatal(e)
		}
		return path
	}
	file := ref("operator-secret")
	reg := map[string]string{"client_id": "private-client", "client_secret_file": file}
	login := write("applications.json", map[string]any{"google": reg})
	w, p, a := rand.Text(), rand.Text(), rand.Text()
	grant := map[string]any{"workspace": w, "project": p, "actor": a, "alias": "issues", "provider": "github", "scope": "example/private", "resource_id": "17", "revision": 1, "read_ref": "reader.ref"}
	write("bindings.json", []any{grant})
	reader := ref("reader.ref")
	flags := []string{"-login-providers", login, "-require-login", "google", "-tracker-bindings", dir, "-workspace", w, "-project", p, "-actor", a, "-alias", "issues"}
	check := func(args []string, success bool, expected string) setupReport {
		t.Helper()
		var buf bytes.Buffer
		e := accessCheck(args, &buf)
		if (e == nil) != success {
			t.Fatalf("unexpected availability: %v", e)
		}
		var report setupReport
		if json.Unmarshal(buf.Bytes(), &report) != nil || report.Schema != "minka.operator.access.v1" || report.LiveVerified || report.Requests != 0 || len(report.Login) != 3 || !strings.Contains(buf.String(), expected) {
			t.Fatal("incomplete report")
		}
		s := buf.String()
		if e != nil {
			s += e.Error()
		}
		for _, private := range []string{dir, "private-client", "reader.ref", "example/private", "operator-secret", w, p, a} {
			if strings.Contains(s, private) {
				t.Fatal("private metadata in report")
			}
		}
		return report
	}
	r := check(flags, true, "/api/v1/auth/google/callback")
	if r.Tracker == nil || r.Tracker.Read != "metadata_checked" || r.Tracker.Create != "not_configured" || r.Login[1].State != "metadata_checked" {
		t.Fatal("incorrect reference status")
	}
	check(append(flags, "-require-create"), false, "tracker.create.not_configured")
	other := append([]string(nil), flags...)
	other[11] = rand.Text()
	if r = check(other, false, "tracker.read.scoped_grant_required"); r.Tracker.Provider != "" {
		t.Fatal("unrelated grant disclosed")
	}
	if err = os.Chmod(reader, 0644); err != nil {
		t.Fatal(err)
	}
	check(flags, false, "tracker.read.reference_unavailable")
	if err = os.Chmod(reader, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(file, 0644); err != nil {
		t.Fatal(err)
	}
	check(flags, false, "google.reference_unavailable")
	if err = os.Chmod(file, 0600); err != nil {
		t.Fatal(err)
	}
	write("applications.json", map[string]any{"google": reg, "github": reg})
	for _, invalid := range [][]string{flags, {"-require-create"}, {"-origin", "http://plain.invalid"}, {"-origin", "https://example.invalid/path"}, {"-tracker-bindings", dir}} {
		var buf bytes.Buffer
		if accessCheck(invalid, &buf) == nil || buf.Len() != 0 {
			t.Fatal("accepted ambiguous or partial registration")
		}
	}
}
