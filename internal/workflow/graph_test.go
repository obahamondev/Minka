package workflow

import (
	"os"
	"strings"
	"testing"
)

func TestPolicy(t *testing.T) {
	b, e := os.ReadFile("../../workflows/mvp.yaml")
	if e != nil {
		t.Fatal(e)
	}
	if _, e := Parse(b); e != nil {
		t.Fatal(e)
	}
	for _, p := range [][2]string{{"needs: [spec_gate]", "needs: [spec]"}, {"needs: [implement]", "needs: [build]"}, {"needs: [spec]", "needs: [missing]"}, {"id: qa_plan", "id: triage"}, {"enabled: false", "enabled: true"}, {"context: fresh", "context: shared"}, {"tickets: 1", "tickets: 0"}, {"gates:", "unknown:"}} {
		if _, e := Parse([]byte(strings.ReplaceAll(string(b), p[0], p[1]))); e == nil {
			t.Fatal(p)
		}
	}
}
