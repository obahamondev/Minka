package localrun

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"io"
	"maps"
	"slices"

	"github.com/obahamondev/Minka"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/pilot"
)

// These are review documents, not a stack request. A tag, a local approval
// and a checksum can never select a destination or grant a cloud operation.
type cloudReview struct {
	Schema       string          `json:"schema"`
	Synthetic    bool            `json:"synthetic"`
	Ticket       string          `json:"ticket"`
	Revision     int             `json:"revision"`
	Version      int             `json:"version"`
	Subject      string          `json:"subject"`
	Event        string          `json:"event"`
	Evidence     string          `json:"evidence_sha256"`
	Source       *Origin         `json:"source"`
	Approval     Decision        `json:"local_design_approval"`
	Package      string          `json:"package"`
	Tests        string          `json:"tests"`
	Image        ValidationImage `json:"validation_image"`
	ServiceImage *ServiceImage   `json:"service_image,omitempty"`
	Delivery     Delivery        `json:"delivery"`
	Check        reviewTarget    `json:"check"`
	Service      reviewTarget    `json:"service"`
}

type reviewTarget struct {
	Digest   string            `json:"template_sha256"`
	Template json.RawMessage   `json:"template"`
	Inputs   map[string]string `json:"bound"`
	Missing  []string          `json:"unresolved"`
	Blocks   []string          `json:"blocked_by"`
}

func previewTarget(t Ticket, d Delivery, service bool) (reviewTarget, error) {
	name, digest := "review-CHECK.template.json", d.CheckTemplate
	if service {
		name, digest = "review-SERVICE.template.json", d.ServiceTemplate
	}
	raw, err := minka.IntegrationInput("ci/plans/" + name)
	if err != nil || !domain.Digest(digest) || domain.Hash(raw) != digest || d.CheckTemplate == d.ServiceTemplate {
		return reviewTarget{}, domain.ErrCorrupt
	}
	var plan struct {
		Parameters map[string]json.RawMessage
		Rules      map[string]struct {
			Assertions []struct{ Assert json.RawMessage }
		}
		Resources map[string]struct{ Type string }
	}
	if json.Unmarshal(raw, &plan) != nil {
		return reviewTarget{}, domain.ErrCorrupt
	}
	rule := plan.Rules["NoExecution"].Assertions
	_, hasService := plan.Resources["Service"]
	if len(rule) != 1 || string(rule[0].Assert) != `{"Fn::Equals":["preview","authorized"]}` ||
		hasService != service || plan.Resources["Task"].Type != "AWS::ECS::TaskDefinition" ||
		plan.Resources["ExecutionRole"].Type != "AWS::IAM::Role" ||
		(service && plan.Resources["Service"].Type != "AWS::ECS::Service") {
		return reviewTarget{}, domain.ErrCorrupt
	}
	inputs := map[string]string{"Candidate": t.Candidate.Head, "Ticket": t.ID, "Design": t.Doc.Manifest}
	blocks := []string{"aws_identity", "private_network", "effective_iam", "approved_total", "immutable_repository", "current_scan", "ecr_publication", "account_diff", "release_decision"}
	if service {
		// No path may suggest running the test executable as a service.
		if t.Service == nil {
			blocks = append(blocks, "service_image")
		} else {
			if !t.Service.bound(t) {
				return reviewTarget{}, domain.ErrCorrupt
			}
			inputs["ManifestDigest"] = t.Service.Manifest
		}
		blocks = append(blocks, "previous_healthy_digest", "independent_health")
	} else {
		inputs["ManifestDigest"] = t.Image.Manifest
		blocks = append(blocks, "bounded_runner")
	}
	for param := range inputs {
		if _, ok := plan.Parameters[param]; !ok {
			return reviewTarget{}, domain.ErrCorrupt
		}
		delete(plan.Parameters, param)
	}
	return reviewTarget{digest, raw, inputs, slices.Sorted(maps.Keys(plan.Parameters)), blocks}, nil
}

// Recreate the complete archive from the bounded, in-memory executable.
// No file is extracted, mounted or run. This binds the actual archive to the
// locked tests, candidate label, entry point, platform, config and manifest.
func verifyCheckImage(v *ValidationImage, raw []byte) error {
	return verifyOCI((*OCIImage)(v), raw, nil)
}

func verifyServiceImage(v *ServiceImage, raw []byte) error {
	if v == nil {
		return domain.ErrCorrupt
	}
	return verifyOCI(&v.OCIImage, raw, &v.Material)
}

func verifyOCI(v *OCIImage, raw []byte, material *pilot.ServiceMaterial) error {
	if v == nil || len(raw) != v.Bytes || len(raw) > 48<<20 || domain.Hash(raw) != v.Archive {
		return domain.ErrCorrupt
	}
	member := func(data []byte, name string, maxBytes int64) ([]byte, error) {
		r := tar.NewReader(bytes.NewReader(data))
		for {
			h, err := r.Next()
			if err != nil || h.Typeflag != tar.TypeReg {
				return nil, domain.ErrCorrupt
			}
			if h.Name != name {
				continue
			}
			if h.Size <= 0 || h.Size > maxBytes {
				return nil, domain.ErrCorrupt
			}
			b, err := io.ReadAll(io.LimitReader(r, h.Size))
			if err != nil || int64(len(b)) != h.Size {
				return nil, domain.ErrCorrupt
			}
			return b, nil
		}
	}
	layer, err := member(raw, blob(v.Layer), 33<<20)
	if err != nil || domain.Hash(layer) != v.Layer {
		return domain.ErrCorrupt
	}
	name := "verify"
	if material != nil {
		name = "service"
	}
	exe, err := member(layer, name, 32<<20)
	if err != nil || domain.Hash(exe) != v.Executable {
		return domain.ErrCorrupt
	}
	expected, data, err := assembleOCI(v.Compile, v.Tests, exe, material)
	if err != nil || domain.Key(expected) != domain.Key(v) || !bytes.Equal(data, raw) {
		return domain.ErrCorrupt
	}
	return nil
}

// Called inside the same read transaction as the evidence export, after
// revalidating the design, decisions, event chain, build, tests and package.
func (c *change) cloudReview(t Ticket, ev Event, evidence []byte, d *Delivery) ([]byte, error) {
	if d == nil || t.Profile != c.j.profile || t.Approval == nil || t.Package == "" || t.Image == nil {
		return nil, domain.ErrDenied
	}
	if d.Authorization || d.Budget != 0 || d.Mode != "offline" || d.Controller != t.Profile.Operator ||
		!t.Image.bound(t) || ev.Subject != t.subject() || len(evidence) == 0 ||
		(t.Doc.Origin != nil && t.Doc.Origin.Mode != "synthetic") {
		return nil, domain.ErrCorrupt
	}
	raw, err := object(c.tx, t.Image.Archive)
	if err != nil || verifyCheckImage(t.Image, raw) != nil {
		return nil, domain.ErrCorrupt
	}
	if t.Service != nil {
		raw, err := object(c.tx, t.Service.Archive)
		if err != nil || verifyServiceImage(t.Service, raw) != nil {
			return nil, domain.ErrCorrupt
		}
	}
	return renderReview(t, ev, evidence, d)
}

func renderReview(t Ticket, ev Event, evidence []byte, d *Delivery) ([]byte, error) {
	check, err := previewTarget(t, *d, false)
	if err != nil {
		return nil, err
	}
	service, err := previewTarget(t, *d, true)
	if err != nil {
		return nil, err
	}
	return json.Marshal(cloudReview{
		Schema: "minka.aws.review.v1", Synthetic: true, Ticket: t.ID, Revision: t.Revision, Version: t.Version,
		Subject: t.subject(), Event: ev.Hash, Evidence: domain.Hash(evidence), Source: t.Doc.Origin,
		Approval: *t.Approval, Package: t.Package, Tests: t.Doc.TestHash, Image: *t.Image, Delivery: *d,
		Check: check, Service: service, ServiceImage: t.Service,
	})
}
