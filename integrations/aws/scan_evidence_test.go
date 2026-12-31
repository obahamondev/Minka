package awstarget

import (
	"bytes"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
)

func TestScanInputVerification(t *testing.T) {
	x := makePublish(t, 0)
	e, s := x.publisher.Evidence, x.publisher.Scan
	f := x.mr.material.facts
	if err := e.check(s, f, x.sbom); err != nil {
		t.Fatal("test scan rejected", err)
	}
	b, _ := json.Marshal(e)
	if string(b) != "{}" || fmt.Sprintf("%#v", e) != "[private scan]" || fmt.Sprint(e) != "[private scan]" {
		t.Fatal("private report rendered")
	}
	change := func(in []byte, before, after string) []byte {
		t.Helper()
		if !bytes.Contains(in, []byte(before)) {
			t.Fatal("missing fixture marker", before)
		}
		return bytes.Replace(in, []byte(before), []byte(after), 1)
	}
	for _, reason := range []string{"tool", "archive", "stale-db", "future-db", "wrong-feed", "expired-feed", "report", "config", "alias", "no-packages", "wrong-file", "version", "cve", "secret", "unacknowledged-low", "sbom", "extra", "missing"} {
		t.Run(reason, func(t *testing.T) {
			a, ev, inv := s, e, x.sbom
			switch reason {
			case "tool":
				a.Scanner = domain.Key("tool")
			case "archive":
				a.ScannerArchive = domain.Key("archive")
			case "wrong-feed":
				a.CorroboratedDB = domain.Key("other database")
			case "stale-db", "future-db", "expired-feed":
				start, end := a.Scanned-90, a.Expires+60
				switch reason {
				case "stale-db":
					start -= 86400
				case "future-db":
					start = a.Scanned + 1
				case "expired-feed":
					end = a.Expires - 1
				}
				ev.metadata = dataJSON(t, map[string]any{"Version": 2, "UpdatedAt": time.Unix(start, 0).UTC(), "NextUpdate": time.Unix(end, 0).UTC()})
			case "config":
				ev.report = change(ev.report, f.Config, f.Manifest)
			case "alias":
				ev.report = change(ev.report, "\"SchemaVersion\":2", "\"schemaVersion\":1,\"SchemaVersion\":2")
			case "report":
				ev.report = nil
			case "wrong-file":
				ev.report = change(ev.report, "service", "verify")
			case "no-packages":
				ev.report = change(ev.report, "Packages", "missing")
			case "version":
				ev.report = change(ev.report, "1.26.12", "1.26.11")
			case "secret":
				ev.report = change(ev.report, "\"Packages\":", "\"Secrets\":[{}],\"Packages\":")
			case "cve", "unacknowledged-low":
				level := "CRITICAL"
				if reason == "unacknowledged-low" {
					level = "LOW"
				}
				ev.report = change(ev.report, "\"Packages\":", "\"Vulnerabilities\":[{\"Severity\":\""+level+"\"}],\"Packages\":")
			case "sbom":
				inv = change(inv, "1.26.12", "1.26.11")
			case "extra":
				inv = change(inv, "\"components\":[", "\"components\":[{\"name\":\"other\"},")
			case "missing":
				inv = nil
			}
			// Even a recomputed statement must agree with raw inventory and findings.
			a.Report = domain.Hash(ev.report)
			a.DatabaseMetadata = domain.Hash(ev.metadata)
			a.SBOM = domain.Hash(inv)
			if err := ev.check(a, f, inv); err == nil {
				t.Fatal("invalid evidence accepted", reason)
			}
		})
	}
	if len(x.mr.attempts) != 0 {
		t.Fatal("scanner verification produced a write")
	}
	t.Log("synthetic raw input only: scanner pins, two matching feed digests, freshness, image config, packages and CycloneDX inventory")
}
