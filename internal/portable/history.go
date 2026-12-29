package portable

import (
	"bytes"
	"context"
	"crypto/tls"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/obahamondev/Minka/internal/agent"
	"github.com/obahamondev/Minka/internal/design"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/phase"
)

// This one historical receipt is explicitly pinned. Its digest identifies
// the operator's file, not a provider signature or an authorization. Keep it
// out of the stateful Archive/Journal path, which requires a full transfer.
const (
	receiptFile  = "sha256:6ccddef381b35663251ee78b807b91a28c47173f5930b63738c148a00cf771ad"
	receiptProof = "sha256:6ff20b50387f22471efb8181c5962c39dd7f475842873c0ac2ea209bb557f068"
	reviewReader = "sha256:b2a9f779b8c5ee82c0bbcb00b75c41846afbde55ffb890f6b997021a285c3005"
)

// Public, read-only report generated using the pinned receipt, the
// reviewed narrative and an independent Actions recheck. No raw receipt.
//
//go:embed history/pilot-42.json
var published []byte

// HistorySHA256 identifies the exact public projection shipped by this build.
const HistorySHA256 = "sha256:7bf33eee97e427a926eaa7fa6d8df06821be72d337d04a8866724337d04b8a49"

// PublishedHistory validates an exact archived report. It neither imports
// a ticket nor asserts the continued availability of GitHub or a worker.
func PublishedHistory() (History, error) {
	var h History
	if domain.Hash(published) != HistorySHA256 || domain.Strict(published, &h) != nil ||
		h.Schema != "minka.history.v1" || h.ReceiptSHA256 != receiptFile || h.Proof != receiptProof ||
		h.ExecutionAuthorized || h.JournalVerified || h.CostUSD != nil || !publicNarrative(h.Design) {
		return History{}, domain.ErrCorrupt
	}
	return h, nil
}

// The public projection is an allowlist. Never embed Checkpoint or Turn.
// No thread, operator, decision ID, request, account or local state escapes.
type History struct {
	Schema, Basis, Ticket, Revision, Title, Requirement                   string
	ReceiptSHA256, Proof, Manifest, SpecDigest, SpecOutput, ArchiveSHA256 string
	Files                                                                 map[string]design.Entry
	Design                                                                Narrative
	Criteria                                                              []phase.Criterion
	DecisionRecorded                                                      bool
	JournalVerified                                                       bool
	ExecutionAuthorized                                                   bool
	Spec, Development                                                     TurnWindow
	Tokens                                                                int64
	CostUSD                                                               *float64
	Base, SHA, Candidate, Workflow, URL, Status                           string
	Run, BuildJob, QAJob                                                  int64
	Attempt, Passed                                                       int
	Completed                                                             time.Time
}

type TurnWindow struct {
	Started, Completed time.Time
	Tokens             int64
}

func observe(turn Turn) TurnWindow {
	return TurnWindow{turn.Started, turn.Completed, turn.Tokens}
}

func consistent(e Evidence) bool {
	s, d := e.Spec, e.Development
	proof := e.Proof
	e.Proof = ""
	if proof != domain.Key("portable-evidence.v1", e, trustedInputs) ||
		e.Basis != Basis || e.Ticket != "PILOT-42" || e.Revision != "v1" ||
		e.Status != "portable_checks_passed" || !domain.Digest(e.Manifest) ||
		!domain.Digest(e.Request) || !domain.Digest(e.Decision) || !domain.Digest(e.Candidate) ||
		e.Subject != domain.Key("portable.approve.v1", e.Request, s, e.Manifest) ||
		d == nil || s.Role != "spec" || d.Role != "implement" || s.Input != e.Request ||
		s.Thread == d.Thread || s.Turn == d.Turn || e.CostUSD != nil ||
		d.Started.Before(s.Completed) || !d.Completed.Before(s.Started.Add(30*time.Minute)) ||
		e.Completed.Before(d.Completed) || e.Completed.After(time.Now().UTC()) ||
		e.Workflow != workflow || e.Run <= 0 || e.Attempt < 1 || e.BuildJob <= 0 || e.QAJob <= 0 ||
		e.BuildJob == e.QAJob || e.Passed != 3 || !domain.SHA(e.SHA) || !domain.SHA(e.Base) || e.Base == e.SHA ||
		e.URL != fmt.Sprintf("https://github.com/%s/actions/runs/%d/attempts/%d", repo, e.Run, e.Attempt) {
		return false
	}
	for _, v := range []Turn{s, *d} {
		if v.Tokens <= 0 || v.Tokens > MaxTokens || v.Started.Unix() <= 0 || v.Completed.Before(v.Started) ||
			!domain.Digest(v.Input) || !domain.Digest(v.Thread) || !domain.Digest(v.Turn) || !domain.Digest(v.Server) || !domain.Digest(v.Output) {
			return false
		}
	}
	return e.Tokens == s.Tokens+d.Tokens && e.Tokens <= MaxTokens
}

// InspectHistory accepts only the original exact bytes. Online verification
// is opt-in, never a replay of either turn or a write to an operator ledger.
func InspectHistory(ctx context.Context, ticket []byte, input io.Reader, online bool) (History, []byte, error) {
	var e Evidence
	raw, err := io.ReadAll(io.LimitReader(input, MaxTransferBytes+1))
	if err != nil || len(raw) > MaxTransferBytes || domain.Hash(raw) != receiptFile ||
		domain.Strict(raw, &e) != nil || e.Proof != receiptProof || !consistent(e) {
		return History{}, nil, fmt.Errorf("historical receipt: %w", domain.ErrCorrupt)
	}
	c, err := loadContract(ticket)
	if err != nil {
		return History{}, nil, err
	}
	recorded, err := PublishedHistory()
	if err != nil {
		return History{}, nil, err
	}
	n := recorded.Design
	answer, err := json.Marshal(n)
	if err != nil || agent.AnswerDigest(answer) != e.Spec.Output {
		return History{}, nil, fmt.Errorf("spec output: %w", domain.ErrCorrupt)
	}
	b, err := c.renderPinned(e.Base, e.Request, answer)
	if err != nil || manifest(b) != e.Manifest || domain.Hash(b["review.es.html"]) != reviewReader {
		return History{}, nil, fmt.Errorf("review reproduction: %w", domain.ErrCorrupt)
	}
	archive, err := design.Archive(b, c.scope(e.Request), e.Manifest)
	if err != nil {
		return History{}, nil, err
	}
	m, err := design.VerifyArchive(bytes.NewReader(archive), e.Manifest)
	if err != nil {
		return History{}, nil, err
	}
	if online {
		cp := e.Checkpoint
		cp.Status = "waiting_for_independent_ci"
		// Only this explicit, read-only audit of public, pinned URLs uses
		// the environment's standard HTTPS egress. Never send the receipt,
		// a token or an operator ID. Controller traffic stays separate.
		transport := &http.Transport{Proxy: http.ProxyFromEnvironment, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}}
		fresh, err := collectActions(ctx, cp, domain.Hash(c.tests), e.SHA, e.Run, e.Attempt, transport)
		if err != nil {
			return History{}, nil, fmt.Errorf("public Actions check: %w", err)
		}
		if fresh.Proof != e.Proof {
			return History{}, nil, domain.ErrCorrupt
		}
	}
	result := History{
		Schema: "minka.history.v1", Basis: e.Basis, Ticket: e.Ticket, Revision: e.Revision,
		Title: c.item.Title, Requirement: c.item.Body,
		ReceiptSHA256: receiptFile, Proof: e.Proof, Manifest: e.Manifest, SpecDigest: m.Source, SpecOutput: e.Spec.Output,
		ArchiveSHA256: domain.Hash(archive), Files: m.Files, Design: n, Criteria: c.criteria,
		DecisionRecorded: true, Spec: observe(e.Spec), Development: observe(*e.Development), Tokens: e.Tokens,
		Base: e.Base, SHA: e.SHA, Candidate: e.Candidate, Workflow: e.Workflow, URL: e.URL, Status: e.Status,
		Run: e.Run, BuildJob: e.BuildJob, QAJob: e.QAJob, Attempt: e.Attempt, Passed: e.Passed, Completed: e.Completed,
	}
	canonical, err := json.MarshalIndent(result, "", "  ")
	if err != nil || !bytes.Equal(append(canonical, '\n'), published) {
		return History{}, nil, fmt.Errorf("public history comparison: %w", domain.ErrCorrupt)
	}
	return result, archive, nil
}
