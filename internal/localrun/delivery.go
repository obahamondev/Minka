package localrun

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/obahamondev/Minka"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/pilot"
	"github.com/obahamondev/Minka/internal/tracker"
)

// Optional public, aggregate-only hosted receipts linked at package time.
// Never read CI claims from a ticket, writable browser setting or network.
// These checks are offline consistency checks, not an online attestation.
var HostedArchive string

// Inspect emits only the strictly parsed public records for this build.
// It opens neither an installation nor a network connection.
func Inspect(out io.Writer) error {
	rev, err := revision()
	if err != nil {
		return err
	}
	b, err := archivedChecks(HostedArchive, rev)
	if err != nil {
		return err
	}
	doc := map[string]any{"controller": rev, "mode": "offline", "live_verified": false, "cloud_authorized": false}
	if b != nil {
		doc["qualification"] = b.Qualification
		doc["validation"] = b.Task
		doc["service"] = b.Service
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(doc)
}

type scanSummary struct {
	Tool     string    `json:"trivy"`
	Database string    `json:"db_sha256"`
	Updated  time.Time `json:"db_updated"`
	Packages int       `json:"packages"`
	High     *int      `json:"high_or_critical"`
	Other    *int      `json:"other_findings"`
	Secrets  *int      `json:"secrets"`
}
type containerCheck struct {
	Schema     string      `json:"schema"`
	Controller string      `json:"controller"`
	Run        int64       `json:"run"`
	Attempt    int64       `json:"attempt"`
	Candidate  string      `json:"candidate"`
	Tests      string      `json:"tests"`
	Manifest   string      `json:"manifest"`
	Archive    string      `json:"archive"`
	Config     string      `json:"config"`
	Rebuilds   int         `json:"rebuilds"`
	Checks     int         `json:"checks"`
	Results    string      `json:"results_sha256"`
	SBOM       string      `json:"sbom_sha256"`
	Scan       scanSummary `json:"scan"`
	Synthetic  bool        `json:"synthetic"`
	Release    *bool       `json:"release_authorized"`
}

// SERVICE and CHECK are independently scanned by the same immutable job.
// Only the fixed, networkless synthetic probe can be matched offline.
type serviceCheck struct {
	containerCheck
	Executable string                `json:"executable"`
	Material   pilot.ServiceMaterial `json:"material"`
	Probe      string                `json:"probe_sha256"`
	Network    string                `json:"network"`
	Healthy    bool                  `json:"self_check"`
	HTTP       []int                 `json:"http"`
	Stopped    bool                  `json:"stopped"`
	Exit       *int                  `json:"exit"`
}

type hostedBundle struct {
	Qualification tracker.SuiteReceipt `json:"qualification"`
	Task          containerCheck       `json:"task"`
	Service       *serviceCheck        `json:"service"`
}

func (a containerCheck) valid(revision string, run, attempt int64, completed time.Time) bool {
	return a.Schema == "minka.validation.ci.v1" && a.validScan(revision, run, attempt, completed)
}

func (a containerCheck) validScan(revision string, run, attempt int64, completed time.Time) bool {
	r := a.Scan
	return a.Controller == revision && domain.SHA(revision) &&
		a.Run == run && run > 0 && a.Attempt == attempt && attempt > 0 && a.Release != nil && !*a.Release && a.Synthetic && a.Checks == 3 && a.Rebuilds == 2 &&
		domain.SHA(a.Candidate) && domain.Digest(a.Tests) && domain.Digest(a.Manifest) && domain.Digest(a.Archive) && domain.Digest(a.Config) &&
		domain.Digest("sha256:"+a.Results) && domain.Digest("sha256:"+a.SBOM) && r.Tool == "0.77.0" && r.Packages > 0 &&
		domain.Digest("sha256:"+r.Database) && !r.Updated.IsZero() && !r.Updated.After(completed) &&
		r.High != nil && *r.High == 0 && r.Secrets != nil && *r.Secrets == 0 && r.Other != nil && *r.Other >= 0
}

func (a containerCheck) matches(t Ticket) bool {
	return a.Controller == t.Profile.Operator && t.Image.bound(t) && a.Candidate == t.Candidate.Head &&
		a.Tests == t.Doc.TestHash && a.Manifest == t.Image.Manifest && a.Archive == t.Image.Archive && a.Config == t.Image.Config
}

func (s *serviceCheck) valid(task containerCheck, completed time.Time) bool {
	const expected = "GET /pulse 200\nPOST /pulse 405\nGET /pulse/missing 404\n"
	if s == nil || s.Schema != "minka.service.ci.v1" || !s.validScan(task.Controller, task.Run, task.Attempt, completed) {
		return false
	}
	m := s.Material
	return s.Candidate == task.Candidate && s.Tests == task.Tests && s.Config != task.Config && s.Archive != task.Archive &&
		s.Manifest != task.Manifest && s.SBOM != task.SBOM && s.Scan.Database == task.Scan.Database && s.Scan.Updated.Equal(task.Scan.Updated) &&
		domain.Digest(s.Executable) && domain.Digest(m.CandidateSource) && domain.Digest(m.Handler) && m.Path == "/pulse" &&
		domain.Digest(m.Source) && m.Source != m.CandidateSource && domain.Digest("sha256:"+s.Probe) &&
		s.Network == "none" && s.Healthy && s.Stopped && s.Exit != nil && *s.Exit == 0 &&
		len(s.HTTP) == 3 && s.HTTP[0] == 200 && s.HTTP[1] == 405 && s.HTTP[2] == 404 &&
		"sha256:"+s.Results == domain.Hash([]byte(expected))
}

func (s *serviceCheck) matches(t Ticket) bool {
	return s != nil && t.Service.bound(t) && s.Controller == t.Profile.Operator &&
		s.Candidate == t.Candidate.Head && s.Tests == t.Doc.TestHash && s.Material == t.Service.Material &&
		s.Manifest == t.Service.Manifest && s.Config == t.Service.Config && s.Archive == t.Service.Archive && s.Executable == t.Service.Executable
}

func archivedChecks(raw, rev string) (*hostedBundle, error) {
	if raw == "" {
		return nil, nil
	}
	if len(raw) > 32<<10 {
		return nil, domain.ErrCorrupt
	}
	data, err := base64.StdEncoding.Strict().DecodeString(raw)
	var b hostedBundle
	if err != nil || domain.Sensitive(data) || domain.Strict(data, &b) != nil ||
		!b.Qualification.ReviewArchiveMatches("qualification", rev) {
		return nil, domain.ErrCorrupt
	}
	for _, job := range b.Qualification.Jobs {
		if job.Name == "arm-validation" && b.Task.valid(rev, b.Qualification.Run, b.Qualification.Attempt, job.Completed) && b.Service.valid(b.Task, job.Completed) {
			return &b, nil
		}
	}
	return nil, domain.ErrCorrupt
}

type Estimate struct {
	Region      string  `json:"region"`
	Platform    string  `json:"platform"`
	Source      string  `json:"source"`
	Seconds     int64   `json:"seconds"`
	CPUPrice    int64   `json:"vcpu_second_picousd"`
	MemoryPrice int64   `json:"gb_second_picousd"`
	Compute     string  `json:"compute_usd"`
	Bill        *string `json:"actual_usd"`
	Total       *string `json:"total_usd"`
}

func illustrativeCost() Estimate {
	// US East (N. Virginia) Linux ARM pricing example, per vCPU and GB.
	// One task only, 1/4 vCPU and 1/2 GB. Integer trillionths of USD.
	const cpu, ram = 8994400, 988900
	seconds := max(int64(60), int64(releaseTTL/time.Second))
	cost := (cpu/4 + ram/2) * seconds
	return Estimate{Region: "us-east-1", Platform: "linux/arm64", Source: "https://aws.amazon.com/fargate/pricing/", Seconds: seconds,
		CPUPrice: cpu, MemoryPrice: ram, Compute: fmt.Sprintf("%d.%012d", cost/1e12, cost%1e12)}
}

type Delivery struct {
	Mode            string          `json:"mode"`
	Controller      string          `json:"controller"`
	InputDigest     string          `json:"cdk_inputs"`
	CheckTemplate   string          `json:"check_template"`
	ServiceTemplate string          `json:"service_template"`
	Purpose         string          `json:"task_purpose"`
	Estimate        Estimate        `json:"estimate"`
	Run             int64           `json:"run,omitempty"`
	Attempt         int64           `json:"attempt,omitempty"`
	SuiteProof      string          `json:"ci_proof,omitempty"`
	CI              string          `json:"ci_source,omitempty"`
	TemplateJob     int64           `json:"template_job,omitempty"`
	ImageJob        int64           `json:"image_job,omitempty"`
	Check           *containerCheck `json:"matched_check,omitempty"`
	ImageState      string          `json:"image_state"`
	ServiceState    string          `json:"service_image_state"`
	Service         *serviceCheck   `json:"matched_service,omitempty"`
	Authorization   bool            `json:"cloud_authorized"`
	Budget          int             `json:"cloud_budget_usd"`
	Blocks          []string        `json:"blocks"`
}

func delivery(t Ticket, b *hostedBundle) (Delivery, error) {
	inputs, err := minka.IntegrationInput("ci/qualify-cdk.sha256")
	if err != nil {
		return Delivery{}, domain.ErrCorrupt
	}
	plans, err := minka.IntegrationInput("ci/qualify-plans.sha256")
	if err != nil {
		return Delivery{}, domain.ErrCorrupt
	}
	sums := strings.Fields(string(plans))
	if len(sums) != 4 || sums[1] != "review-CHECK.template.json" || sums[3] != "review-SERVICE.template.json" ||
		!domain.Digest("sha256:"+sums[0]) || !domain.Digest("sha256:"+sums[2]) || sums[0] == sums[2] {
		return Delivery{}, domain.ErrCorrupt
	}
	d := Delivery{Mode: "offline", Controller: t.Profile.Operator, InputDigest: domain.Hash(inputs), CheckTemplate: "sha256:" + sums[0],
		ServiceTemplate: "sha256:" + sums[2], Purpose: "acceptance-only", Estimate: illustrativeCost(), ImageState: "pending", ServiceState: "pending",
		Blocks: []string{"aws_identity", "private_network", "effective_iam", "approved_total", "immutable_repository", "current_scan", "ecr_publication", "account_diff", "release_decision", "previous_healthy_digest", "independent_health"}}
	if t.Service == nil {
		d.Blocks = append(d.Blocks, "service_image")
	} else if !t.Service.bound(t) {
		return Delivery{}, domain.ErrCorrupt
	} else {
		d.ServiceState = "unscanned"
	}
	if t.Image != nil {
		if !t.Image.bound(t) || !domain.Digest(t.Package) {
			return Delivery{}, domain.ErrCorrupt
		}
		d.ImageState = "unscanned"
	}
	if b != nil && b.Qualification.SHA == d.Controller {
		d.Run = b.Qualification.Run
		d.Attempt = b.Qualification.Attempt
		d.CI = b.Qualification.URL
		d.SuiteProof = b.Qualification.Proof
		for _, j := range b.Qualification.Jobs {
			switch j.Name {
			case "arm-validation":
				d.ImageJob = j.ID
			case "template":
				d.TemplateJob = j.ID
			}
		}
		if t.Service != nil && b.Service != nil {
			d.ServiceState = "different_artifact"
			if b.Task.matches(t) && b.Service.matches(t) {
				d.Service = b.Service
				d.ServiceState = "archived_match"
			}
		}
		if t.Image != nil {
			d.ImageState = "different_artifact"
			if b.Task.matches(t) {
				d.Check = &b.Task
				d.ImageState = "archived_match"
			}
		}
	}
	return d, nil
}
