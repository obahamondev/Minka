package localrun

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"os"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/pilot"
)

// An offline consistency check is not an attestation. No account, destination,
// approval, endpoint or SDK client can be supplied on this command surface.
type offlinePlan struct {
	Schema         string       `json:"schema"`
	Profile        string       `json:"profile"`
	Review         string       `json:"review_sha256"`
	Evidence       string       `json:"evidence_sha256"`
	Controller     string       `json:"controller"`
	Candidate      string       `json:"candidate"`
	Ticket         string       `json:"ticket"`
	Revision       int          `json:"revision"`
	Version        int          `json:"version"`
	Event          string       `json:"event"`
	Manifest       string       `json:"design_sha256"`
	Package        string       `json:"package_sha256"`
	Tests          string       `json:"tests_sha256"`
	Check          string       `json:"acceptance_only_digest"`
	Service        string       `json:"service_digest"`
	ServiceArchive string       `json:"service_archive_sha256"`
	BytesChecked   bool         `json:"service_bytes_verified"`
	Health         string       `json:"service_health_path"`
	Template       string       `json:"service_template_sha256"`
	Unresolved     []string     `json:"unresolved_inputs"`
	Blocks         []string     `json:"blocked_by"`
	Cost           *int         `json:"total_cost_usd"`
	Budget         int          `json:"permitted_cloud_budget_usd"`
	Recovery       testRecovery `json:"test_limits"`
}

// Proposed bounds for review, never a running watchdog or a price quote.
type testRecovery struct {
	Desired     int     `json:"desired_tasks"`
	Peak        int     `json:"peak_tasks"`
	Window      int     `json:"max_seconds"`
	Predecessor *string `json:"verified_previous_digest"`
	WhenAbsent  string  `json:"first_failure"`
	Stopped     bool    `json:"cloud_stop_verified"`
	Clean       bool    `json:"cloud_cleanup_verified"`
}
type planResult struct {
	Operation       string      `json:"operation"`
	Status          string      `json:"status"`
	Plan            offlinePlan `json:"plan"`
	ID              string      `json:"plan_sha256"`
	Receipt         string      `json:"receipt_sha256"`
	Synthetic       bool        `json:"synthetic"`
	CloudAuthorized bool        `json:"cloud_authorized"`
	AWSRequests     int         `json:"aws_requests"`
}

// Read only the two known members, never extract. Byte-for-byte reconstruction
// also checks manifest, ordering, ZIP headers and trailing or hidden content.
func readHandoff(r io.Reader, pin string) (exportEvidence, []byte, []byte, error) {
	const max = 2 << 20
	var doc exportEvidence
	bad := func() (exportEvidence, []byte, []byte, error) { return exportEvidence{}, nil, nil, domain.ErrCorrupt }
	raw, err := io.ReadAll(io.LimitReader(r, max+1))
	if err != nil || len(raw) > max {
		return bad()
	}
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil || len(z.File) != 3 {
		return bad()
	}
	parts := map[string][]byte{}
	for i, name := range []string{"aws-review.json", "evidence.json", "SHA256SUMS"} {
		f := z.File[i]
		if f.Name != name || f.Method != zip.Store || f.UncompressedSize64 > max || f.UncompressedSize64 != f.CompressedSize64 {
			return bad()
		}
		if i == 2 {
			break
		}
		rc, err := f.Open()
		if err != nil {
			return bad()
		}
		b, err := io.ReadAll(io.LimitReader(rc, max+1))
		closeErr := rc.Close()
		if err != nil || closeErr != nil || len(b) > max || len(b) == 0 {
			return bad()
		}
		parts[name] = b
	}
	review, body := parts["aws-review.json"], parts["evidence.json"]
	if domain.Hash(review) != pin || domain.Strict(body, &doc) != nil {
		return bad()
	}
	canonical, err := evidenceZip(parts)
	if err != nil || !bytes.Equal(canonical, raw) {
		return bad()
	}
	return doc, body, review, nil
}

func (x exportEvidence) historicDecision(d *Decision, from, action string) bool {
	if d == nil || d.Actor != reviewer || d.Version < 1 || d.Version >= len(x.Events) || d.At >= d.Expires {
		return false
	}
	prior, next := x.Events[d.Version-1], x.Events[d.Version]
	return prior.Stage == from && prior.Subject == d.Subject && prior.At <= d.At &&
		prior.Revision == x.Ticket.Revision && next.Revision == x.Ticket.Revision &&
		next.Actor == d.Actor && next.At == d.At && next.Action == action &&
		((from == awaiting && (next.Stage == developing || next.Stage == queued)) || (from == staged && next.Stage == starting))
}

func (x exportEvidence) verifyHistory() bool {
	t := x.Ticket
	if t.Version < 1 || len(x.Events) != t.Version || t.Creator != creator || t.Revision < 1 || !ticketPattern.MatchString(t.ID) {
		return false
	}
	var prev Event
	for i, ev := range x.Events {
		if ev.ID != t.ID || ev.Version != i+1 || ev.Sequence <= prev.Sequence || ev.Previous != prev.Hash ||
			ev.At < prev.At || ev.Revision < 1 || ev.Revision < prev.Revision || ev.Revision > prev.Revision+1 ||
			!domain.Digest(ev.Subject) || ev.Hash != ev.digest(t.Profile.Workspace) {
			return false
		}
		prev = ev
	}
	return prev.Subject == t.subject() && prev.Revision == t.Revision && prev.Stage == t.Stage && prev.At == t.Updated &&
		x.historicDecision(t.Approval, awaiting, "spec_approved") &&
		(t.Release == nil || (t.Release.Version > t.Approval.Version && x.historicDecision(t.Release, staged, "local_release_approved")))
}

func verifyHandoff(r io.Reader, pin, rev string) (offlinePlan, *ServiceImage, error) {
	doc, body, review, err := readHandoff(r, pin)
	if err != nil {
		return offlinePlan{}, nil, err
	}
	return verifyDocuments(doc, body, review, pin, rev)
}

func verifyDocuments(doc exportEvidence, body, review []byte, pin, rev string) (offlinePlan, *ServiceImage, error) {
	bad := func() (offlinePlan, *ServiceImage, error) { return offlinePlan{}, nil, domain.ErrCorrupt }
	if domain.Hash(review) != pin {
		return bad()
	}
	t := doc.Ticket
	if doc.Mode != Profile || doc.Scope != evidenceScope() || domain.Key(doc.Usage) != domain.Key(usage()) ||
		!domain.SHA(rev) || t.Profile.Operator != rev || t.Profile.Contract != Profile || t.Profile.Project != project ||
		!domain.ID(t.Profile.Workspace) || !doc.verifyHistory() || (t.Doc.Origin != nil && t.Doc.Origin.Mode != "synthetic") ||
		!validReceipt(t, t.Build, 0) || !validReceipt(t, t.QA, 3) || t.Build.CommandHash == t.QA.CommandHash ||
		!domain.Digest(t.Package) || !domain.Digest(t.Binary) || !t.Service.bound(t) ||
		t.Candidate.Base != t.Profile.Base || t.Candidate.Base == t.Candidate.Head || !domain.SHA(t.Profile.Base) ||
		!domain.Digest(t.Candidate.Diff) || len(t.Candidate.Files) != 1 {
		return bad()
	}
	design, err := t.verifyReview()
	if err != nil {
		return bad()
	}
	_, material, err := pilot.ServiceSource(design.plan)
	if err != nil || material != t.Service.Material {
		return bad()
	}
	tests, err := pilot.LocalTests(design.item)
	if err != nil || domain.Hash(tests) != t.Doc.TestHash {
		return bad()
	}
	hosted, err := archivedChecks(HostedArchive, rev)
	if err != nil {
		return bad()
	}
	d, err := delivery(t, hosted)
	if err != nil || domain.Key(doc.Delivery) != domain.Key(d) || d.Mode != "offline" || d.Authorization || d.Budget != 0 {
		return bad()
	}
	last := doc.Events[t.Version-1]
	expected, err := renderReview(t, last, body, &d)
	if err != nil || !bytes.Equal(expected, review) {
		return bad()
	}
	target, err := previewTarget(t, d, true)
	if err != nil || target.Inputs["ManifestDigest"] != t.Service.Manifest || len(target.Blocks) == 0 {
		return bad()
	}
	return offlinePlan{Schema: "minka.aws.offline-plan.v1", Profile: Profile, Review: pin, Evidence: domain.Hash(body), Controller: rev,
		Candidate: t.Candidate.Head, Ticket: t.ID, Revision: t.Revision, Version: t.Version, Event: last.Hash,
		Manifest: t.Doc.Manifest, Package: t.Package, Tests: t.Doc.TestHash, Check: t.Image.Manifest,
		Service: t.Service.Manifest, ServiceArchive: t.Service.Archive, Health: material.Path, Template: target.Digest,
		Unresolved: target.Missing, Blocks: target.Blocks,
		Recovery: testRecovery{Desired: 1, Peak: 2, Window: 900, WhenAbsent: "stop_and_verify_cleanup"}}, t.Service, nil
}

func checkServiceArchive(name string, image *ServiceImage) error {
	info, err := os.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() != int64(image.Bytes) || info.Size() > 48<<20 {
		return domain.ErrCorrupt
	}
	f, err := os.Open(name)
	if err != nil {
		return domain.ErrCorrupt
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) || !opened.Mode().IsRegular() {
		return domain.ErrCorrupt
	}
	b, err := io.ReadAll(io.LimitReader(f, (48<<20)+1))
	if err != nil {
		return domain.ErrCorrupt
	}
	return verifyServiceImage(image, b)
}

// AWSCommand only accepts evidence exported by the exact clean controller.
// A local plan never enters the privileged release broker, even on replay.
func AWSCommand(args []string, in io.Reader, out io.Writer) error {
	rev, err := revision()
	if err != nil {
		return err
	}
	return offlineAWS(args, in, out, rev)
}

func offlineAWS(args []string, in io.Reader, out io.Writer, rev string) error {
	if len(args) > 0 && (args[0] == "status" || args[0] == "verify") {
		return cdCommand(args, in, out, rev)
	}
	if len(args) < 3 || (args[0] != "plan" && args[0] != "apply") || args[1] != "-review" || !domain.Digest(args[2]) {
		return domain.ErrInvalid
	}
	op, pin, want := args[0], args[2], ""
	rest := args[3:]
	if op == "apply" {
		if len(rest) < 2 || rest[0] != "-plan" || !domain.Digest(rest[1]) {
			return domain.ErrInvalid
		}
		want, rest = rest[1], rest[2:]
	}
	if len(rest) > 0 && (len(rest) != 2 || rest[0] != "-service" || rest[1] == "") {
		return domain.ErrInvalid
	}
	plan, service, err := verifyHandoff(in, pin, rev)
	if err != nil {
		return err
	}
	if len(rest) == 2 {
		if err = checkServiceArchive(rest[1], service); err != nil {
			return err
		}
		plan.BytesChecked = true
	}
	raw, err := json.Marshal(plan)
	if err != nil {
		return domain.ErrCorrupt
	}
	result := planResult{Operation: op, Status: "offline_blocked", Plan: plan, ID: domain.Hash(raw), Synthetic: true}
	if op == "apply" {
		if want != result.ID {
			return domain.ErrStale
		}
		result.Status = "denied"
	}
	result.Receipt = domain.Key("minka.aws.offline-receipt.v1", result)
	if err := json.NewEncoder(out).Encode(result); err != nil {
		return err
	}
	if op == "apply" {
		return domain.ErrDenied
	}
	return nil
}
