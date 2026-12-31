package localrun

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/pilot"
)

func TestFargateReviewInputs(t *testing.T) {
	rec := pilot.Receipt{SHA: strings.Repeat("f", 40)}
	v, data, err := makeImage(rec, domain.Hash([]byte("contract")), []byte("inert binary"))
	if err != nil || verifyCheckImage(v, data) != nil {
		t.Fatal("valid OCI rejected", err)
	}
	for _, field := range []string{"manifest", "test", "layer", "config", "verify", "addition", "source"} {
		other := *v
		raw := data
		bad := domain.Hash(nil)
		switch field {
		case "manifest":
			other.Manifest = bad
		case "test":
			other.Tests = bad
		case "layer":
			other.Layer = bad
		case "config":
			other.Config = bad
		case "verify":
			other.Executable = bad
		case "addition":
			raw = append(bytes.Clone(data), 0)
			other.Archive = domain.Hash(raw)
			other.Bytes = len(raw)
		case "source":
			other.Compile.SHA = strings.Repeat("d", 40)
		}
		if !errors.Is(verifyCheckImage(&other, raw), domain.ErrCorrupt) {
			t.Fatal("accepted divergent OCI", field)
		}
	}
	ticket := Ticket{ID: "LAB-5", Candidate: &pilot.Candidate{Head: rec.SHA}, Profile: testProfile}
	d, err := delivery(ticket, nil)
	if err != nil {
		t.Fatal(err)
	}
	ticket.Image = v
	ticket.Doc.Manifest = domain.Hash([]byte("revision"))
	for _, svc := range []bool{false, true} {
		target, err := previewTarget(ticket, d, svc)
		if err != nil || target.Inputs["Design"] != ticket.Doc.Manifest || target.Inputs["Candidate"] != rec.SHA ||
			domain.Hash(target.Template) != target.Digest || !slices.Contains(target.Blocks, "release_decision") ||
			!slices.Contains(target.Missing, "Repository") || !slices.Contains(target.Missing, "BootstrapVersion") ||
			slices.Contains(target.Missing, "ManifestDigest") != svc || slices.Contains(target.Missing, "TargetGroup") != svc ||
			slices.Contains(target.Blocks, "service_image") != svc || slices.Contains(target.Blocks, "bounded_runner") == svc ||
			(svc && target.Inputs["ManifestDigest"] != "") || (!svc && target.Inputs["ManifestDigest"] != v.Manifest) {
			t.Fatal("crossed cloud inputs", svc, err)
		}
		swapped := d
		swapped.CheckTemplate, swapped.ServiceTemplate = d.ServiceTemplate, d.CheckTemplate
		if _, err = previewTarget(ticket, swapped, svc); err == nil {
			t.Fatal("swapped artifact", svc)
		}
	}
}

func assertCloudExport(t *testing.T, j *journal, snapshot Ticket) []byte {
	t.Helper()
	download := func(name string) []byte {
		b, err := j.download(t.Context(), snapshot.ID, snapshot.Version, snapshot.subject(), name)
		if err != nil {
			t.Fatal(name, err)
		}
		return b
	}
	b := download("aws-review.json")
	var x cloudReview
	if json.Unmarshal(b, &x) != nil || x.Schema != "minka.aws.review.v1" || !x.Synthetic ||
		x.Subject != snapshot.subject() || x.Approval != *snapshot.Approval ||
		x.Check.Inputs["ManifestDigest"] != snapshot.Image.Manifest ||
		snapshot.Service == nil || x.ServiceImage == nil || *x.ServiceImage != *snapshot.Service ||
		x.Service.Inputs["ManifestDigest"] != snapshot.Service.Manifest || x.ServiceImage.Manifest == snapshot.Image.Manifest ||
		slices.Contains(x.Service.Missing, "ManifestDigest") || slices.Contains(x.Service.Blocks, "service_image") ||
		!slices.Contains(x.Service.Blocks, "previous_healthy_digest") || !slices.Contains(x.Service.Blocks, "current_scan") ||
		bytes.Contains(x.Service.Template, []byte(snapshot.Image.Manifest)) ||
		x.Package != snapshot.Package || x.Delivery.Mode != "offline" || x.Delivery.Authorization || x.Delivery.Budget != 0 ||
		x.Delivery.Estimate.Bill != nil || x.Evidence != domain.Hash(download("evidence.json")) ||
		domain.Hash(x.Check.Template) != x.Delivery.CheckTemplate || domain.Hash(x.Service.Template) != x.Delivery.ServiceTemplate ||
		!domain.Digest(x.Event) || domain.Sensitive(b) {
		t.Fatal("incorrect offline review")
	}
	assertOfflinePlan(t, j, snapshot, domain.Hash(b), download)
	return b
}
