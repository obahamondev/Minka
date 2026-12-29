package main

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func TestReadiness(t *testing.T) {
	w := httptest.NewRecorder()
	routes().ServeHTTP(w, httptest.NewRequest("GET", "/ready", nil))
	if w.Code != 200 {
		t.Fatalf("AC-01: got HTTP %d", w.Code)
	}
	var got map[string]string
	if w.Header().Get("Content-Type") != "application/json" || json.Unmarshal(w.Body.Bytes(), &got) != nil || got["status"] != "ready" {
		t.Fatalf("AC-01: unexpected response %s", w.Body)
	}
}
func TestMethod(t *testing.T) {
	w := httptest.NewRecorder()
	routes().ServeHTTP(w, httptest.NewRequest("POST", "/ready", nil))
	if w.Code != 405 {
		t.Fatalf("AC-02: got HTTP %d", w.Code)
	}
}
func TestUnknown(t *testing.T) {
	w := httptest.NewRecorder()
	routes().ServeHTTP(w, httptest.NewRequest("GET", "/ready/missing", nil))
	if w.Code != 404 {
		t.Fatalf("AC-03: got HTTP %d", w.Code)
	}
}
