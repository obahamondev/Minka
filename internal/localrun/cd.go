package localrun

import (
	"encoding/json"
	"io"

	"github.com/obahamondev/Minka/internal/domain"
)

// cdReceipt is a reproducible observation. It has no release authority, cloud
// inputs, timestamps from the observer, local addresses or operator secrets.
type cdReceipt struct {
	Schema          string      `json:"schema"`
	Status          string      `json:"status"`
	Synthetic       bool        `json:"synthetic"`
	CloudAuthorized bool        `json:"cloud_authorized"`
	Deployed        bool        `json:"deployed"`
	AWSRequests     int         `json:"aws_requests"`
	Plan            offlinePlan `json:"plan"`
	PlanID          string      `json:"plan_sha256"`
	Approval        string      `json:"design_decision_sha256"`
	Build           string      `json:"build_sha256"`
	QA              string      `json:"qa_sha256"`
	QAPassed        int         `json:"qa_passed"`
	LocalStage      string      `json:"local_stage"`
	Release         string      `json:"local_release_decision_sha256,omitempty"`
	HTTP            []int       `json:"local_http"`
	Closed          bool        `json:"local_closed"`
	Rollback        bool        `json:"local_rollback_verified"`
	Next            string      `json:"next"`
}

// Called only after checking the handoff and the complete SERVICE image.
// Repeatable from the same immutable evidence even if a newer ticket exists.
func projectCD(doc exportEvidence, p offlinePlan) ([]byte, error) {
	t := doc.Ticket
	p.BytesChecked = true
	b, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	r := cdReceipt{Schema: "minka.cd.local.v1", Status: "offline_blocked", Synthetic: true, Plan: p, PlanID: domain.Hash(b), Approval: domain.Key(t.Approval), Build: domain.Key(t.Build), QA: domain.Key(t.QA), QAPassed: t.QA.Passed, LocalStage: t.Stage, HTTP: []int{},
		Next: "Obtain independent SERVICE scan and SBOM for this digest, then review the TEST target, guard, cost and a separate release authorization."}
	// Account for retries and queueing without crediting steps from an older
	// revision, a previous authorization or an unrelated actor.
	i := t.Approval.Version + 1
	observed := func(action, stage string) bool {
		for i < len(doc.Events) {
			e := doc.Events[i]
			i++
			if e.Action == action {
				return e.Stage == stage && e.Actor == controller && e.Revision == t.Revision
			}
		}
		return false
	}
	if !observed("candidate_recorded", building) || !observed("build_passed", verifying) || !observed("acceptance_passed", packing) || !observed("archive_sealed", staged) {
		return nil, domain.ErrCorrupt
	}
	if t.Release != nil {
		if i > t.Release.Version {
			return nil, domain.ErrCorrupt
		}
		r.Release = domain.Key(t.Release)
		i = t.Release.Version + 1
	}
	if len(t.Launch.Checks) > 0 {
		if t.Release == nil || !loopback(t.Launch.Address) || len(t.Launch.Checks) != 3 || len(t.Doc.Checks) != 3 || !observed("socket_bound", probing) || !observed("health_passed", live) {
			return nil, domain.ErrCorrupt
		}
		for n, c := range t.Launch.Checks {
			want := t.Doc.Checks[n]
			if c.Request != want.Request || c.Code != want.Code || c.Elapsed < 0 || !domain.Digest(c.Digest) {
				return nil, domain.ErrCorrupt
			}
			r.HTTP = append(r.HTTP, c.Code)
		}
	}
	if t.Launch.Closed {
		last := doc.Events[len(doc.Events)-1]
		if t.Stage != stopped || t.Release == nil || !loopback(t.Launch.Address) || last.Actor != controller {
			return nil, domain.ErrCorrupt
		}
		r.Closed = true
		if last.Action == "rollback_checked" {
			prev := doc.Events[len(doc.Events)-2]
			if t.Problem != "" || prev.Action != "stop_requested" || prev.Stage != stopping || (prev.Actor != creator && prev.Actor != reviewer) || prev.Revision != t.Revision {
				return nil, domain.ErrCorrupt
			}
			r.Rollback = len(r.HTTP) == 3
		}
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	return append(raw, '\n'), nil
}

func cdCommand(args []string, in io.Reader, out io.Writer, rev string) error {
	if len(args) < 3 || args[1] != "-review" || !domain.Digest(args[2]) {
		return domain.ErrInvalid
	}
	pin, expected, rest := args[2], "", args[3:]
	if args[0] == "verify" {
		if len(rest) != 4 || rest[0] != "-receipt" || !domain.Digest(rest[1]) {
			return domain.ErrInvalid
		}
		expected, rest = rest[1], rest[2:]
	}
	if len(rest) != 2 || rest[0] != "-service" || rest[1] == "" {
		return domain.ErrInvalid
	}
	doc, body, review, err := readHandoff(in, pin)
	if err != nil {
		return err
	}
	plan, image, err := verifyDocuments(doc, body, review, pin, rev)
	if err != nil {
		return err
	}
	if err = checkServiceArchive(rest[1], image); err != nil {
		return err
	}
	raw, err := projectCD(doc, plan)
	if err != nil {
		return err
	}
	if expected != "" && domain.Hash(raw) != expected {
		return domain.ErrStale
	}
	_, err = out.Write(raw)
	return err
}
