package localrun

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/design"
	"github.com/obahamondev/Minka/internal/domain"
)

var sample = Draft{"Expose readiness", "/pulse", "healthy"}
var testProfile = profile("local-a", strings.Repeat("d", 40), strings.Repeat("b", 40))

func TestBoundReview(t *testing.T) {
	now := time.Date(2026, 12, 30, 17, 0, 0, 0, time.UTC)
	a, err := compileReview(testProfile, sample, "LAB-1", 1, now)
	if err != nil {
		t.Fatal(err)
	}
	if a.doc.Artifacts != 10 || domain.Hash(a.content[design.Index]) != a.doc.Manifest {
		t.Fatal("manifest and archive disagree")
	}
	b, err := compileReview(testProfile, sample, "LAB-1", 1, now)
	if err != nil || !bytes.Equal(a.zip, b.zip) {
		t.Fatal("non-deterministic", err)
	}
	for _, change := range []string{"workspace", "project", "revision", "scope", "operator", "base"} {
		p := testProfile
		d := sample
		rev := 1
		switch change {
		case "workspace":
			p.Workspace = "other"
		case "project":
			p.Project = "other"
		case "revision":
			rev = 2
		case "scope":
			d.Status = "different"
		case "operator":
			p.Operator = strings.Repeat("3", 40)
		case "base":
			p.Base = strings.Repeat("2", 40)
		}
		other, e := compileReview(p, d, "LAB-1", rev, now)
		if e == nil && other.doc.Manifest == a.doc.Manifest {
			t.Fatal("unbound", change)
		}
	}
	for _, bad := range []Draft{{"<script>", "/ok", "ok"}, {"Synthetic", "//other", "ok"}, {"Synthetic", "/a/..", "ok"}, {"Synthetic", "/a?auth=x", "ok"}, {"Synthetic", "/a", "x\n"}, {"Synthetic", "/a", "ok\";echo"}, {"Synthetic", "/a", strings.Repeat("x", 26)}} {
		if _, err := bad.preview(testProfile); err == nil {
			t.Fatalf("accepted %#v", bad)
		}
	}
}
