package release

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"testing"
	"time"
)

func receiptZip(t *testing.T, parts ...any) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for i := 0; i < len(parts); i += 2 {
		f, e := w.Create(parts[i].(string))
		if e != nil {
			t.Fatal(e)
		}
		raw, ok := parts[i+1].([]byte)
		if !ok {
			raw, e = json.Marshal(parts[i+1])
			if e != nil {
				t.Fatal(e)
			}
		}
		if _, e = f.Write(raw); e != nil {
			t.Fatal(e)
		}
	}
	if e := w.Close(); e != nil {
		t.Fatal(e)
	}
	return buf.Bytes()
}

func testStageArchives(t *testing.T, report CatalogSmoke, direct CatalogAccess, review []byte, controller string, build CatalogBuild, now time.Time) {
	t.Helper()
	stage := CatalogStageRecord{CatalogBuild: build, Deployment: report.Deployment, URL: report.URL, State: report.State, Target: report.Target, Verified: report.Verified, TrafficPromoted: report.TrafficPromoted}
	staged := receiptZip(t, "deployment.json", stage)
	smoke := receiptZip(t, "receipt.json", report, "access.json", direct)
	start := now.Add(-time.Hour)
	check := func(s, h []byte, at time.Time) bool {
		v, e := CheckCatalogStageArchives(s, h, review, controller, build, at, now)
		return e == nil && v.Valid(build, at, now) && v.HTTPChecks == 25 && v.DirectChecks == 10
	}
	if !check(staged, smoke, start) {
		t.Fatal("valid structural archives rejected")
	}
	mismatched := stage
	mismatched.Deployment = "dpl_other"
	if check(receiptZip(t, "deployment.json", mismatched), smoke, start) || check(staged, smoke, now) {
		t.Fatal("mixed deployment or evidence from before CI")
	}
	for name, v := range map[string][]byte{
		"parent":   receiptZip(t, "../receipt.json", report, "access.json", direct),
		"extra":    receiptZip(t, "receipt.json", report, "access.json", direct, "item.txt", []byte("extra")),
		"repeated": receiptZip(t, "receipt.json", report, "receipt.json", report),
		"expanded": receiptZip(t, "receipt.json", report, "access.json", make([]byte, 16385)),
		"invalid":  smoke[:len(smoke)-1],
	} {
		if check(staged, v, start) {
			t.Error(name)
		}
	}
}
