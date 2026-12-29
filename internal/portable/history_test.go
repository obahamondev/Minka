package portable

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/obahamondev/Minka"
	"github.com/obahamondev/Minka/internal/agent"
	"github.com/obahamondev/Minka/internal/domain"
)

func TestHistoricalPilotProjection(t *testing.T) {
	h, err := PublishedHistory()
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.MarshalIndent(h, "", "  ")
	if err != nil || !bytes.Equal(append(data, '\n'), published) {
		t.Fatal("noncanonical report")
	}
	raw, err := json.Marshal(h.Design)
	if err != nil || agent.AnswerDigest(raw) != h.SpecOutput || h.Files["review.es.html"].Digest != reviewReader ||
		len(h.Files) != 10 || len(h.Criteria) != 3 || h.Tokens != h.Spec.Tokens+h.Development.Tokens ||
		h.Status != "portable_checks_passed" || h.Passed != 3 || !h.DecisionRecorded ||
		h.SHA != "719783c0b4fab3e9a6ee652e5aeddeba8118e1f4" || h.Attempt != 1 || h.Run != 52530045557 {
		t.Fatal("pilot evidence drift")
	}
	for _, key := range []string{"Request", "Thread", "DecisionID", "Server", "Turn", "Subject", "Approver", "Expires", "Model", "Prompt"} {
		if bytes.Contains(data, []byte("\""+key+"\":")) {
			t.Fatalf("private or absent field %s", key)
		}
	}
	// Neither the projection nor any unpinned file is itself a receipt.
	for _, input := range []string{"", string(data), string(published), strings.Repeat("a", MaxTransferBytes+1), `{"Proof":"` + receiptProof + `"}`} {
		if _, b, e := InspectHistory(t.Context(), minka.PortableTicket(), strings.NewReader(input), true); e == nil || len(b) != 0 {
			t.Fatal("substitution accepted")
		}
	}
}

func TestHistoricalConstraintsEvenAfterRehash(t *testing.T) {
	makeCase := func() Evidence {
		t0 := time.Unix(1700000000, 0).UTC()
		turn := func(role string, start time.Time) Turn {
			return Turn{Role: role, Input: domain.Key(role, "in"), Thread: domain.Key(role, "thread"), Turn: domain.Key(role, "turn"), Server: domain.Key(role, "server"), Output: domain.Key(role, "out"), Tokens: 20, Started: start, Completed: start.Add(time.Second)}
		}
		s := turn("spec", t0)
		d := turn("implement", t0.Add(time.Minute))
		cp := Checkpoint{Basis: Basis, Ticket: "PILOT-42", Revision: "v1", Base: strings.Repeat("a", 40), Request: s.Input, Spec: s, Decision: domain.Key("decision"), Development: &d, Manifest: domain.Key("manifest"), Candidate: domain.Key("candidate"), Status: "portable_checks_passed", Tokens: 40}
		cp.Subject = domain.Key("portable.approve.v1", cp.Request, s, cp.Manifest)
		return Evidence{Checkpoint: cp, SHA: strings.Repeat("b", 40), Workflow: workflow, URL: "https://github.com/" + repo + "/actions/runs/1/attempts/1", Run: 1, Attempt: 1, BuildJob: 2, QAJob: 3, Completed: t0.Add(2 * time.Minute), Passed: 3}
	}
	seal := func(e *Evidence) { e.Proof = domain.Key("portable-evidence.v1", *e, trustedInputs) }
	ok := makeCase()
	seal(&ok)
	if !consistent(ok) {
		t.Fatal("structural validation")
	}
	ok.SHA = strings.Repeat("f", 40)
	if consistent(ok) {
		t.Fatal("proof mismatch")
	}
	for name, change := range map[string]func(*Evidence){
		"manifest": func(e *Evidence) { e.Manifest = domain.Key("different") },
		"session":  func(e *Evidence) { e.Development.Thread = e.Spec.Thread },
		"turn":     func(e *Evidence) { e.Development.Turn = e.Spec.Turn },
		"time":     func(e *Evidence) { e.Development.Started = e.Spec.Started },
		"job":      func(e *Evidence) { e.QAJob = e.BuildJob },
		"tokens":   func(e *Evidence) { e.Tokens++ },
		"price":    func(e *Evidence) { e.CostUSD = new(float64) },
		"decision": func(e *Evidence) { e.Decision = "" },
		"url":      func(e *Evidence) { e.URL = "https://example.invalid" },
		"revision": func(e *Evidence) { e.Revision = "v2" },
	} {
		e := makeCase()
		change(&e)
		seal(&e)
		if consistent(e) {
			t.Error(name)
		}
	}
}
