package localrun

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/pilot"
)

// This archive is evidence and a local artifact only. The launcher will never
// execute a member of this archive. It obtains a fresh pinned build instead.
type proof struct {
	Profile       ProfileInfo      `json:"profile"`
	Ticket        string           `json:"ticket"`
	Revision      int              `json:"revision"`
	Manifest      string           `json:"manifest"`
	ReviewArchive string           `json:"review_archive"`
	Approval      Decision         `json:"approval"`
	Candidate     pilot.Candidate  `json:"candidate"`
	TestDigest    string           `json:"test_digest"`
	Build         pilot.Receipt    `json:"build"`
	QA            pilot.Receipt    `json:"qa"`
	Binary        string           `json:"binary"`
	Image         *ValidationImage `json:"validation_image,omitempty"`
	Service       *ServiceImage    `json:"service_image,omitempty"`
}

func validReceipt(t Ticket, r *pilot.Receipt, want int) bool {
	return r != nil && t.Candidate != nil && r.Exit == 0 && r.Passed == want && r.DurationMS >= 0 && r.Toolchain == t.Profile.Toolchain &&
		domain.Digest(r.CommandHash) && domain.Digest(r.LogDigest) && r.SHA == t.Candidate.Head && domain.SHA(r.SHA)
}
func packageArtifact(t Ticket, r review, bin, patch []byte) ([]byte, error) {
	if t.Approval == nil || !validReceipt(t, t.Build, 0) || !validReceipt(t, t.QA, 3) || t.Build.CommandHash == t.QA.CommandHash ||
		t.Candidate.Base != t.Profile.Base || !domain.SHA(t.Candidate.Head) || t.Candidate.Base == t.Candidate.Head || domain.Hash(bin) != t.Binary ||
		domain.Hash(patch) != t.Candidate.Diff || domain.Key(t.Doc) != domain.Key(r.doc) {
		return nil, domain.ErrCorrupt
	}
	src, err := pilot.LocalSource(r.plan)
	if err != nil || len(t.Candidate.Files) != 1 || domain.Hash(src) != t.Candidate.Files["main.go"] {
		return nil, domain.ErrCorrupt
	}
	tests, err := pilot.LocalTests(r.item)
	if err != nil || domain.Hash(tests) != t.Doc.TestHash {
		return nil, domain.ErrCorrupt
	}
	if t.Image != nil && !t.Image.bound(t) {
		return nil, domain.ErrCorrupt
	}
	receipt, err := json.MarshalIndent(proof{t.Profile, t.ID, t.Revision, t.Doc.Manifest, t.Doc.Archive, *t.Approval, *t.Candidate, t.Doc.TestHash, *t.Build, *t.QA, t.Binary, t.Image, t.Service}, "", "  ")
	if err != nil || domain.Sensitive(receipt) {
		return nil, domain.ErrCorrupt
	}
	files := map[string][]byte{"src/go.mod": []byte(pilot.Module), "src/main.go": src, "qa/acceptance_test.go": tests, "candidate.patch": patch,
		"review.zip": r.zip, "proof.json": append(receipt, '\n'), "bin/service": bin}
	if t.Service != nil {
		adapter, mat, err := pilot.ServiceSource(r.plan)
		if err != nil || !t.Service.bound(t) || t.Service.Material != mat {
			return nil, domain.ErrCorrupt
		}
		files["service/service_linux_arm64.go"] = adapter
	}
	return evidenceZip(files)
}

func evidenceZip(files map[string][]byte) ([]byte, error) {
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	var hashes strings.Builder
	names := slices.Sorted(maps.Keys(files))
	for _, name := range names {
		fmt.Fprintf(&hashes, "%s  %s\n", strings.TrimPrefix(domain.Hash(files[name]), "sha256:"), name)
	}
	files["SHA256SUMS"] = []byte(hashes.String())
	for _, name := range append(names, "SHA256SUMS") {
		h := &zip.FileHeader{Name: name, Method: zip.Store, ModifiedDate: 33}
		h.SetMode(0600)
		if name == "bin/service" {
			h.SetMode(0700)
		}
		f, err := w.CreateHeader(h)
		if err != nil {
			return nil, err
		}
		if _, err = f.Write(files[name]); err != nil {
			return nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func (c *change) verifyRelease(t Ticket) error {
	if err := c.j.decision(c.tx, t, t.Approval, awaiting); err != nil {
		return err
	}
	if t.Candidate == nil {
		return domain.ErrCorrupt
	}
	r, err := t.verifyReview()
	if err != nil {
		return err
	}
	bin, err := object(c.tx, t.Binary)
	if err != nil {
		return err
	}
	patch, err := object(c.tx, t.Candidate.Diff)
	if err != nil {
		return err
	}
	pack, err := packageArtifact(t, r, bin, patch)
	if err != nil {
		return err
	}
	actual, err := object(c.tx, t.Package)
	if err != nil || !bytes.Equal(pack, actual) {
		return domain.ErrCorrupt
	}
	if t.Image != nil {
		raw, err := object(c.tx, t.Image.Archive)
		if err != nil || len(raw) != t.Image.Bytes {
			return domain.ErrCorrupt
		}
	}
	if t.Service != nil {
		raw, err := object(c.tx, t.Service.Archive)
		if err != nil || len(raw) != t.Service.Bytes {
			return domain.ErrCorrupt
		}
	}
	return nil
}
