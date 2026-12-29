package workflow

import (
	"os"
	"strings"
	"testing"
)

func TestPilotPolicy(t *testing.T) {
	b, e := os.ReadFile("../../workflows/codex-pilot.yaml")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = Parse(b); e != nil {
		t.Fatal(e)
	}
	for _, p := range [][2]string{{"mode: pilot", "mode: preview"}, {"id: local_build", "id: staging"}, {"needs: [spec_gate]", "needs: [spec]"}, {"max_tokens: 30000", ""}, {"max_cloud_spend_usd: 0", "max_cloud_spend_usd: 1"}, {"id: qa_execute", "id: merge"}, {"context: fresh", "context: shared"}, {"spec-bundle.digest", "any"}} {
		if _, e = Parse([]byte(strings.ReplaceAll(string(b), p[0], p[1]))); e == nil {
			t.Fatal(p)
		}
	}
}

func TestPolicy(t *testing.T) {
	b, e := os.ReadFile("../../workflows/mvp.yaml")
	if e != nil {
		t.Fatal(e)
	}
	if _, e := Parse(b); e != nil {
		t.Fatal(e)
	}
	for _, p := range [][2]string{{"needs: [spec_gate]", "needs: [spec]"}, {"needs: [implement]", "needs: [build]"}, {"needs: [spec]", "needs: [missing]"}, {"id: qa_plan", "id: triage"}, {"enabled: false", "enabled: true"}, {"context: fresh", "context: shared"}, {"tickets: 1", "tickets: 0"}, {"gates:", "unknown:"}, {"required_checks.digest", "any"}, {"deployment-profile.digest", "ignored"}, {"spec-bundle.digest", "review"}, {"emits: candidate.v1", "emits: checks.v1"}, {"kind: broker", "kind: broker, provider: codex"}, {"kind: script", "kind: script, environment: production"}, {"emits: review.v1", "emits: review.v1, bind_to: anything"}} {
		if _, e := Parse([]byte(strings.ReplaceAll(string(b), p[0], p[1]))); e == nil {
			t.Fatal(p)
		}
	}
}
