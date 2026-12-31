package agent

import (
	"bytes"
	"encoding/json"
	"github.com/obahamondev/Minka/internal/domain"
)

// AnswerDigest is independent of key order and insignificant whitespace.
// The typed artifact must still pass its role's strict validation.
func AnswerDigest(raw []byte) string {
	if !json.Valid(raw) {
		return ""
	}
	var m map[string]any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if d.Decode(&m) != nil || m == nil {
		return ""
	}
	return domain.Key("model-answer.v1", m)
}

// TurnProof is independently observed by the supervisor on the App Server
// stream. Only digests and counters cross the seal boundary. It is a local
// receipt of a trusted installation, not a provider-signed assertion.
type TurnProof struct {
	Scope, Thread, Turn, Server, Output string
	Tokens                              int64
}

func (p TurnProof) Matches(s Session) bool {
	m := s.Metrics
	if !s.Scope.Valid() || s.Provider != "codex" || !domain.ID(s.Thread) || !domain.ID(s.Turn) || s.Total == nil || *s.Total <= 0 || m == nil || m.Cumulative == nil || !m.Cumulative.valid() || *m.Cumulative.TotalTokens != *s.Total {
		return false
	}
	a := m.Access
	if a.SignedOut || !a.Initialized || !a.ChatGPT || !a.ModelAndEffort || !a.IncludedUsage || !domain.Digest(m.Server) || !domain.Digest(m.Output) {
		return false
	}
	return p.Scope == domain.Key(s.Scope) && p.Thread == domain.Key("thread", s.Thread) && p.Turn == domain.Key("turn", s.Turn) && p.Server == m.Server && p.Output == m.Output && p.Tokens == *s.Total
}
