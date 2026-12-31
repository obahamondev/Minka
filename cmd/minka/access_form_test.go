package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"strings"
	"testing"
)

func TestRegistrationIsOfflineAndPublicOnly(t *testing.T) {
	var out bytes.Buffer
	const origin = "https://auth.example.invalid:8443"
	if err := accessCheck([]string{"-origin", origin, "-form"}, &out); err != nil {
		t.Fatal(err)
	}
	html := out.String()
	for _, need := range []string{"default-src 'none'", "form-action 'none'", "connect-src 'none'", "PRIVATE_PATH/", "/api/v1/auth/github/callback", "/api/v1/auth/microsoft/callback", "/api/v1/auth/google/callback"} {
		if !strings.Contains(html, need) {
			t.Fatal("missing boundary", need)
		}
	}
	if strings.Count(html, origin) != 3 {
		t.Fatal("unexpected callback origin")
	}
	for _, forbidden := range []string{"create_ref", "publisher_id", "<form", "type=\"password\"", "fetch(", "localStorage", "sessionStorage", "innerHTML", "<script src", "unsafe-inline", "HASH_SCRIPT", "HASH_STYLE"} {
		if strings.Contains(html, forbidden) {
			t.Fatal("unexpected power", forbidden)
		}
	}
	for _, tag := range []string{"script", "style"} {
		_, tail, _ := strings.Cut(html, "<"+tag+">")
		body, _, _ := strings.Cut(tail, "</"+tag+">")
		sum := sha256.Sum256([]byte(body))
		if body == "" || strings.Count(html, tag+"-src 'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'") != 1 {
			t.Fatal("content hash", tag)
		}
	}
	for _, arg := range [][]string{{"-origin", "http://example.invalid"}, {"-origin", origin + "/path"}, {"-origin", "https://name:secret@example.invalid"}, {"-tracker-bindings", "private"}, {"-require-create"}, {"-login-providers", ""}, {"-actor", "actor"}} {
		out.Reset()
		if accessCheck(append([]string{"-form"}, arg...), &out) == nil || out.Len() != 0 {
			t.Fatal("invalid form request accepted", arg[0])
		}
	}
}
