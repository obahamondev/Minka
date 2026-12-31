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

func TestDiagramUsesSealedRevision(t *testing.T) {
	when := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	var archives []review
	for i, path := range []string{"/pulse", "/ready"} {
		r, err := compileReview(testProfile, Draft{"Probe service", path, "ready"}, "LAB-1", i+1, when)
		if err != nil {
			t.Fatal(err)
		}
		a, err := r.sketch()
		if err != nil || a.Source != domain.Hash(r.content["architecture.json"]) || !a.Stateless ||
			len(a.Graph.Nodes) != 2 || len(a.Graph.Edges) != 1 ||
			a.Graph.Edges[0].From != "probe" || a.Graph.Edges[0].To != "api" ||
			a.Graph.Edges[0].Endpoint != "GET "+path {
			t.Fatal("unbound architecture", err)
		}
		archives = append(archives, r)
	}
	a, b := archives[0], archives[1]
	a.content["architecture.json"] = b.content["architecture.json"]
	if _, err := a.sketch(); err != domain.ErrCorrupt {
		t.Fatal("accepted foreign revision")
	}
	a.content[design.Index] = b.content[design.Index]
	if _, err := a.sketch(); err != domain.ErrCorrupt {
		t.Fatal("replaced manifest")
	}
}
