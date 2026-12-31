package awstarget

import (
	"encoding/json"
	"slices"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
)

// These pins belong to the independently qualified historical example.
// Changing the image, the workflow or the evidence requires another review.
// No field in this receipt is accepted as an AWS authorization.
const (
	LabManifest = "sha256:dd24848b8d0486576f907f32d530b1ed749f95b701ce823b09711064947de609"
	LabArchive  = "sha256:24d27d640fec5948fb05a90cc7ecf17fb4d3f67017f98194df8c3a5e52be8fcc"
	LabReceipt  = "sha256:ddf8beaf40d8029e81b00397e0d3cbd5f7c5ff659c00ac8ad8fd45f981076dc4"
)

type HistoricalComparison struct {
	Scope         string       `json:"scope"`
	Receipt       string       `json:"receipt"`
	Service       ServiceFacts `json:"service"`
	RunnerCommit  string       `json:"qualification_commit"`
	Job           int64        `json:"job"`
	BuildCount    int          `json:"rebuilds"`
	Smoke         []string     `json:"measured_smoke"`
	SBOM          string       `json:"reported_cyclonedx"`
	InventoryHash string       `json:"normalized_inventory"`
	DB            string       `json:"db"`
	DBNextUpdate  string       `json:"db_next_update"`
	Scanner       string       `json:"scanner"`
	FreshAtTest   bool         `json:"fresh_at_test"`
	Cloud         bool         `json:"cloud_authorized"`
	Released      bool         `json:"released"`
	Blockers      []string     `json:"blocked_by"`
}

// CompareLab reads two files as data. Even the exact bytes can only produce
// a historical comparison. A separate broker owns fresh, signed admissions.
func CompareLab(raw, receipt []byte) (HistoricalComparison, error) {
	var zero HistoricalComparison
	if domain.Hash(receipt) != LabReceipt {
		return zero, domain.ErrCorrupt
	}
	b, err := openService(raw, LabArchive)
	if err != nil {
		return zero, err
	}
	f := b.facts
	var doc struct {
		Outcome     string
		Publication struct{ SHA string }
		Github      struct {
			Job struct {
				ID         int64
				Conclusion string
				Head       string    `json:"head_sha"`
				Start      time.Time `json:"started_at"`
				End        time.Time `json:"completed_at"`
			}
		}
		Identity struct {
			Tests   string `json:"test_spec_sha256"`
			Matched bool   `json:"fully_matched"`
		}
		Result  json.RawMessage `json:"provider_result"`
		Payload string          `json:"provider_result_payload_sha256"`
	}
	var generic map[string]any
	if json.Unmarshal(receipt, &doc) != nil || doc.Outcome != "PASS" || !doc.Identity.Matched || !domain.SHA(doc.Publication.SHA) || doc.Identity.Tests != f.Tests[7:] ||
		doc.Github.Job.ID != 164072234206 || doc.Github.Job.Conclusion != "success" || doc.Github.Job.Head != doc.Publication.SHA ||
		domain.Strict(doc.Result, &generic) != nil {
		return zero, domain.ErrCorrupt
	}
	canonical, err := json.Marshal(generic)
	if err != nil || domain.Hash(canonical) != "sha256:"+doc.Payload {
		return zero, domain.ErrCorrupt
	}
	var p struct {
		Synthetic                                                 bool
		Candidate, Archive, Manifest, Config, Executable, Harness string
		Rebuilds                                                  int
		Service                                                   struct {
			Network      string
			Requests     []string
			SelfCheck    bool `json:"self_check"`
			Stopped, OOM bool
			Exited       int
		}
		Scan struct {
			Tool, Archive, Scanner string
			CDX                    string         `json:"cdx_sha256"`
			Normalized             map[string]any `json:"normalized_inventory"`
			ReviewPending          bool           `json:"review_pending"`
			Findings               int            `json:"high_critical"`
			Lower                  int            `json:"lower_severity"`
			Secrets                int            `json:"secret_matches"`
			DB                     struct {
				SHA     string `json:"sha256"`
				Updated time.Time
				Next    time.Time `json:"next_update"`
			}
		}
	}
	if json.Unmarshal(doc.Result, &p) != nil || !p.Synthetic || p.Candidate != f.Candidate || p.Archive != f.Archive[7:] || f.Manifest != LabManifest || p.Manifest != f.Manifest[7:] ||
		p.Config != f.Config[7:] || p.Executable != f.Executable[7:] || p.Harness != doc.Publication.SHA || p.Rebuilds != 2 ||
		generic["release_authorized"] != false || generic["cloud_authorized"] != false || generic["controller_qualified"] != false {
		return zero, domain.ErrStale
	}
	scan, s := p.Scan, p.Service
	if scan.Tool != "Trivy 0.77.0" || "sha256:"+scan.Archive != trivyArchiveID || "sha256:"+scan.Scanner != trivyBinaryID || !scan.ReviewPending || scan.Findings != 0 || scan.Lower != 0 || scan.Secrets != 0 || !domain.Digest("sha256:"+scan.CDX) ||
		!domain.Digest("sha256:"+scan.DB.SHA) || doc.Github.Job.Start.Before(scan.DB.Updated) || !doc.Github.Job.End.Before(scan.DB.Next) ||
		scan.Normalized["bomFormat"] != "CycloneDX" || !s.SelfCheck || s.OOM || !s.Stopped || s.Exited != 0 || s.Network != "none" || len(s.Requests) != 3 {
		return zero, domain.ErrDenied
	}
	expected := []string{"GET " + f.Path + " 200", "POST " + f.Path + " 405", "GET " + f.Path + "/missing 404"}
	checks := (SmokeContract{Path: f.Path, ReadyBody: domain.Hash([]byte("{\"status\":\"ready\"}\n")), Tests: f.Tests}).expected()
	for i, prefix := range expected {
		if s.Requests[i] != prefix+" "+checks[i].Body[7:] {
			return zero, domain.ErrStale
		}
	}
	inv, err := json.Marshal(scan.Normalized)
	if err != nil {
		return zero, domain.ErrCorrupt
	}
	return HistoricalComparison{Scope: "offline_historical_synthetic_service_only", Receipt: LabReceipt, Service: f,
		RunnerCommit: p.Harness, Job: doc.Github.Job.ID, BuildCount: p.Rebuilds, Smoke: slices.Clone(expected), SBOM: "sha256:" + scan.CDX, InventoryHash: domain.Hash(inv),
		DB: "sha256:" + scan.DB.SHA, DBNextUpdate: scan.DB.Next.UTC().Format(time.RFC3339Nano), Scanner: scan.Tool, FreshAtTest: true,
		Blockers: []string{"historical_ticket_expired", "normalized_sbom_only", "fresh_review_required", "protected_identity_missing",
			"watchdog_and_budget_unverified", "no_healthy_predecessor", "no_cloud_grant"}}, nil
}
