package localrun

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/obahamondev/Minka/internal/domain"
)

func assertOfflinePlan(t *testing.T, j *journal, current Ticket, pin string, download func(string) []byte) {
	t.Helper()
	raw, err := j.download(t.Context(), current.ID, current.Version, current.subject(), "aws-review.zip")
	// Later reads of the pre-release JSON are allowed for historical comparison.
	if errors.Is(err, domain.ErrStale) {
		head, _, e := j.head(j.db, current.ID)
		if e != nil || head.Version <= current.Version {
			t.Fatal("unexpected stale export", e)
		}
		return
	}
	if err != nil {
		t.Fatal("offline export", err)
	}
	controller := current.Profile.Operator
	run := func(args []string, input []byte, rev string, want error) []byte {
		t.Helper()
		var out bytes.Buffer
		err := offlineAWS(args, bytes.NewReader(input), &out, rev)
		if !errors.Is(err, want) || (want != nil && want != domain.ErrDenied && out.Len() != 0) {
			t.Fatalf("want %v got %v (receipt bytes %d)", want, err, out.Len())
		}
		return out.Bytes()
	}
	verify := func(b []byte, status string, checked bool) string {
		t.Helper()
		var r planResult
		if domain.Strict(b, &r) != nil || r.Status != status || r.AWSRequests != 0 || !r.Synthetic || r.CloudAuthorized ||
			r.Plan.Cost != nil || r.Plan.Budget != 0 || r.Plan.BytesChecked != checked ||
			r.Plan.Event == "" || r.Plan.Controller != controller || r.Plan.Review != pin || r.Plan.Version != current.Version ||
			r.Plan.Service != current.Service.Manifest || r.Plan.Check != current.Image.Manifest || r.Plan.Health != current.Service.Material.Path ||
			!slices.Contains(r.Plan.Blocks, "release_decision") || !slices.Contains(r.Plan.Blocks, "approved_total") ||
			!slices.Contains(r.Plan.Blocks, "current_scan") || r.Plan.Candidate != current.Candidate.Head {
			t.Fatal("bad receipt", status)
		}
		proof := r.Receipt
		r.Receipt = ""
		plan, _ := json.Marshal(r.Plan)
		if r.ID != domain.Hash(plan) || proof != domain.Key("minka.aws.offline-receipt.v1", r) {
			t.Fatal("incorrect commitment")
		}
		return r.ID
	}
	plan := []string{"plan", "-review", pin}
	b := run(plan, raw, controller, nil)
	id := verify(b, "offline_blocked", false)
	if !bytes.Equal(b, run(plan, raw, controller, nil)) {
		t.Fatal("non-deterministic replay")
	}
	apply := []string{"apply", "-review", pin, "-plan", id}
	denial := run(apply, raw, controller, domain.ErrDenied)
	if verify(denial, "denied", false) != id || !bytes.Equal(denial, run(apply, raw, controller, domain.ErrDenied)) {
		t.Fatal("replay changed denial")
	}
	run([]string{"apply", "-review", pin}, raw, controller, domain.ErrInvalid)
	run(append(slices.Clone(plan), "-account", "test"), raw, controller, domain.ErrInvalid)
	run([]string{"apply", "-review", pin, "-plan", domain.Hash(nil)}, raw, controller, domain.ErrStale)
	run(plan, raw, current.Candidate.Head, domain.ErrCorrupt)
	run([]string{"plan", "-review", domain.Hash(nil)}, raw, controller, domain.ErrCorrupt)
	run(plan, append(bytes.Clone(raw), 0), controller, domain.ErrCorrupt)
	run(plan, raw[:len(raw)/2], controller, domain.ErrCorrupt)
	receipt := download("cd-receipt.json")
	var r cdReceipt
	if domain.Strict(receipt, &r) != nil || r.Deployed || r.CloudAuthorized || r.AWSRequests != 0 || r.Plan.Review != pin || !r.Plan.BytesChecked ||
		r.QAPassed != 3 || r.LocalStage != current.Stage || r.Rollback != (current.Stage == stopped) || r.Closed != current.Launch.Closed {
		t.Fatal("projection disagrees with journal")
	}
	path := filepath.Join(t.TempDir(), "current.tar")
	if err := os.WriteFile(path, download("service.oci.tar"), 0600); err != nil {
		t.Fatal(err)
	}
	status := []string{"status", "-review", pin, "-service", path}
	confirm := []string{"verify", "-review", pin, "-receipt", domain.Hash(receipt), "-service", path}
	for _, op := range [][]string{status, confirm} {
		if !bytes.Equal(receipt, run(op, raw, controller, nil)) {
			t.Fatal("receipt differs across operator and UI")
		}
	}
	confirm[4] = pin
	run(confirm, raw, controller, domain.ErrStale)
	run(status[:3], raw, controller, domain.ErrInvalid)
	run(status, raw, current.Candidate.Head, domain.ErrCorrupt)
	if current.Release != nil {
		if len(r.HTTP) != 3 || r.Release == "" || !r.Rollback {
			t.Fatal("missing local service evidence")
		}
		return
	}

	// Mutations also rebuild the outer checksum and review pin. Self-consistent
	// hashes alone must not bless a different design, actor, test or template.
	for _, mutation := range []string{"event", "approval", "test", "scope", "controller", "check_as_service", "blocks", "grant", "expired", "duplicate"} {
		doc, _, review, err := readHandoff(bytes.NewReader(raw), pin)
		if err != nil {
			t.Fatal(err)
		}
		var x cloudReview
		if json.Unmarshal(review, &x) != nil {
			t.Fatal("invalid review")
		}
		switch mutation {
		case "event":
			doc.Events[0].Action = "other"
		case "approval":
			doc.Ticket.Approval.Actor = creator
		case "test":
			doc.Ticket.QA.Passed = 2
		case "scope":
			doc.Ticket.Profile.Workspace = "another"
		case "controller":
			doc.Ticket.Profile.Operator = current.Candidate.Head
		case "check_as_service":
			x.Service.Inputs["ManifestDigest"] = current.Image.Manifest
		case "blocks":
			x.Service.Blocks = nil
		case "grant":
			x.Delivery.Authorization = true
		case "expired":
			doc.Ticket.Approval.Expires = doc.Ticket.Approval.At
		}
		body, _ := json.MarshalIndent(doc, "", "  ")
		if mutation == "duplicate" {
			body = append([]byte(`{"mode":"local-review-v1",`), body[1:]...)
		}
		x.Evidence = domain.Hash(body)
		bad, _ := json.Marshal(x)
		data, err := evidenceZip(map[string][]byte{"aws-review.json": bad, "evidence.json": body})
		if err != nil {
			t.Fatal(err)
		}
		run([]string{"plan", "-review", domain.Hash(bad)}, data, controller, domain.ErrCorrupt)
	}
	name := filepath.Join(t.TempDir(), "service.oci.tar")
	write := func(raw []byte) {
		t.Helper()
		if err := os.WriteFile(name, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	withImage := append(slices.Clone(plan), "-service", name)
	write(download("validation.oci.tar"))
	run([]string{"status", "-review", pin, "-service", name}, raw, controller, domain.ErrCorrupt)
	run(withImage, raw, controller, domain.ErrCorrupt)
	archive := download("service.oci.tar")
	write(archive)
	sealed := verify(run(withImage, raw, controller, nil), "offline_blocked", true)
	if sealed == id {
		t.Fatal("byte verification must change the plan commitment")
	}
	run(append(slices.Clone(apply), "-service", name), raw, controller, domain.ErrStale)
	archive[len(archive)/2] ^= 1
	write(archive)
	run(withImage, raw, controller, domain.ErrCorrupt)
}
