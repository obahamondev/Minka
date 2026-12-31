//go:build cdrehearsal

package awstarget

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/obahamondev/Minka/internal/domain"
)

// The operator has re-derived these bytes from its export twice (before
// and after restart). These fields bind the test-only issuer to that exact
// observation. Neither the approval nor a scan credential crosses profiles.
type localCD struct {
	Schema     string `json:"schema"`
	Status     string `json:"status"`
	Synthetic  bool   `json:"synthetic"`
	Authorized bool   `json:"cloud_authorized"`
	Deployed   bool   `json:"deployed"`
	Requests   int    `json:"aws_requests"`
	Plan       struct {
		Candidate  string `json:"candidate"`
		Controller string `json:"controller"`
		Ticket     string `json:"ticket"`
		Revision   int64  `json:"revision"`
		Manifest   string `json:"service_digest"`
		Archive    string `json:"service_archive_sha256"`
		Check      string `json:"acceptance_only_digest"`
		Design     string `json:"design_sha256"`
		Tests      string `json:"tests_sha256"`
		Template   string `json:"service_template_sha256"`
		Verified   bool   `json:"service_bytes_verified"`
		Budget     int    `json:"permitted_cloud_budget_usd"`
	} `json:"plan"`
	Build    string `json:"build_sha256"`
	QA       string `json:"qa_sha256"`
	Passed   int    `json:"qa_passed"`
	Closed   bool   `json:"local_closed"`
	Reverted bool   `json:"local_rollback_verified"`
	HTTP     []int  `json:"local_http"`
}

func TestCDRehearsal(t *testing.T) {
	dir, pin := os.Getenv("MINKA_CD_DIR"), os.Getenv("MINKA_CD_PIN")
	if !filepath.IsAbs(dir) || !domain.Digest(pin) {
		t.Fatal("run ci/rehearse-cd.mjs")
	}
	raw, e := os.ReadFile(filepath.Join(dir, "cd-receipt.json"))
	var r localCD
	if e != nil || domain.Hash(raw) != pin || json.Unmarshal(raw, &r) != nil || r.Schema != "minka.cd.local.v1" || r.Status != "offline_blocked" || !r.Synthetic || r.Authorized || r.Deployed || r.Requests != 0 || r.Passed != 3 || !r.Closed || !r.Reverted || !slices.Equal(r.HTTP, []int{200, 405, 404}) {
		t.Fatal("missing exact local receipt")
	}
	p := r.Plan
	image, e := os.ReadFile(filepath.Join(dir, "service.oci.tar"))
	if e != nil || domain.Hash(image) != p.Archive || p.Manifest == LabManifest || p.Archive == LabArchive || p.Controller != os.Getenv("MINKA_CD_HEAD") || !domain.SHA(p.Controller) || p.Revision != 2 || p.Ticket != "LAB-1" || !p.Verified || p.Budget != 0 || p.Manifest == p.Check || !domain.Digest(r.Build) || !domain.Digest(r.QA) || r.Build == r.QA {
		t.Fatal("unbound rehearsal")
	}
	fresh := func() *example {
		x := publishBytes(t, image, p.Revision)
		s, f := &x.publisher, x.mr.material.facts
		if p.Candidate != f.Candidate || p.Tests != f.Tests || p.Manifest != f.Manifest || f.Path != "/dispatch" {
			t.Fatal("different SERVICE")
		}
		s.Custodian.Controller = p.Controller
		a := &s.Registry.Expected
		a.Provenance = pin
		a.Checks[0].Proof = r.Build
		a.Checks[1].Proof = r.QA
		g := x.w.approve(s.Registry.intent(), *a, domain.Key(f), s.Scan.Subject(), publishBundle)
		g.Review.ScanExpires = s.Scan.Expires
		g.Identity.Revision = p.Revision
		g.Identity.Controller = p.Controller
		g.Identity.Design = p.Design
		g.Review.Design = p.Design
		g.Review.CheckDigest = p.Check
		g.Review.Template = p.Template
		x.w.sign(&g, publishBundle)
		s.Grant = g
		return x
	}
	trace := func(mode, result, subject, proof string, steps []string) {
		if !domain.Digest(subject) || !domain.Digest(proof) {
			t.Fatal("missing proof")
		}
		data, _ := json.Marshal(map[string]any{"mode": mode, "synthetic": true, "aws_calls": 0, "receipt": pin, "decision": subject, "proof": proof, "result": result, "actions": steps})
		t.Log("CD_CASE " + string(data))
	}
	for _, mode := range []string{firstECR, firstECS, "compensate"} {
		kind := mode
		if mode == "compensate" {
			kind = firstECS
		}
		a := setupFirstWith(t, kind, fresh())
		if a.j.p.Controller != p.Controller || a.j.p.Revision != p.Revision || a.j.p.Design != p.Design || a.j.p.Service.Manifest != p.Manifest {
			t.Fatal("plan detached")
		}
		a.until("publish")
		a.reserve()
		a.x.mr.fail = "lost"
		receipt, err := a.upload()
		if err != nil || receipt != a.j.p.Publication {
			t.Fatal("publication", err)
		}
		count := len(a.x.mr.attempts)
		a.resume()
		a.step("observe", a.read())
		if mode == "compensate" {
			a.until("health")
			a.reserve()
			y := a.read()
			y.Observation = "unhealthy"
			y.Health = ProbeReport{}
			y.Running = 0
			y.Desired = 0
			y.Targets = 0
			a.step("observe", y)
			if a.s.Next != "stop" || a.s.Verified {
				t.Fatal("first use has no rollback")
			}
		}
		a.until("")
		a.resume()
		if a.s.Registry || a.s.Service || a.s.Image || a.s.Guard || a.s.Network || a.s.Incident || a.s.Next != "" || len(a.x.mr.attempts) != count {
			t.Fatal("cleanup or replay")
		}
		if mode == "compensate" {
			if a.s.Result != "compensated" || !a.s.Failed || !a.s.Stopped || a.s.Verified {
				t.Fatal("unsafe initial failure")
			}
		} else if !a.s.Verified || a.s.Result != "rehearsal-clean" || a.s.Failed {
			t.Fatal("unverified first use")
		}
		if mode == firstECR && (a.s.Started || a.s.Stopped || slices.Contains(a.actions, "start")) {
			t.Fatal("compute in registry-only case")
		}
		trace(kind, a.s.Result, a.j.p.subject(), a.s.Tip, a.actions)
	}
	for _, fail := range []bool{false, true} {
		x, m, s, g := sampleStagingWith(t, fresh())
		if s.Begin(t.Context(), x.publisher.Grant) == nil || m.updates != 0 {
			t.Fatal("publisher approved a rollout")
		}
		m.loseReply = true
		if err := s.Begin(t.Context(), g); !errors.Is(err, domain.ErrUnknown) || m.updates != 1 {
			t.Fatal("lost response", err)
		}
		s.Custodian.DB.Close()
		s.Custodian.DB = journal(t, x.path)
		want, digest := "staging_verified", p.Manifest
		if fail {
			m.degraded = true
			if o, err := s.Observe(t.Context(), g); !errors.Is(err, domain.ErrWait) || o.State != "await_native_recovery" {
				t.Fatal("expected circuit breaker", err)
			}
			m.degraded = false
			m.onCandidate = false
			want, digest = "previous_service_restored", s.Previous.Plan.Artifact.Digest
		}
		o := observed(t, s, g, want)
		if o.Digest != digest || s.Begin(t.Context(), g) == nil || m.updates != 1 {
			t.Fatal("wrong digest or duplicate update")
		}
		if observed(t, s, g, want) != o {
			t.Fatal("lost observation")
		}
		trace("UPDATE", o.State, g.Review.Decision, o.Proof, []string{"verify-predecessor", "publish", "update-once", "restart", "independent-readback", o.State})
	}
}
