package awstarget

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"strings"
	"testing"
	"time"

	jose "github.com/go-jose/go-jose/v4"
	"github.com/obahamondev/Minka/internal/domain"
)

type mockOIDC struct {
	key    InitialIdentity
	signer jose.Signer
}

func trialIssuerFor(t *testing.T) mockOIDC {
	t.Helper()
	k, e := rsa.GenerateKey(rand.Reader, 2048)
	if e != nil {
		t.Fatal(e)
	}
	id := InitialIdentity{KeyID: "ephemeral", Key: &k.PublicKey}
	s, e := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: k}, (&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", id.KeyID))
	if e != nil {
		t.Fatal(e)
	}
	return mockOIDC{id, s}
}
func (m mockOIDC) token(t *testing.T, env, nonce string, at int64, edit map[string]any) []byte {
	t.Helper()
	claims := map[string]any{"iss": trialIssuer, "aud": "sts.amazonaws.com", "sub": "repo:obahamondev@83485107/Minka@1515739487:environment:minka-test-" + env,
		"repository_owner": "obahamondev", "repository_owner_id": "83485107", "ref_type": "branch", "runner_environment": "github-hosted", "repository_visibility": "public",
		"ref": trialRef, "sha": fakeSource, "repository": trialRepo, "repository_id": "1515739487", "run_id": "101", "run_attempt": "1",
		"workflow_ref": trialWorkflow, "workflow_sha": fakeSource, "event_name": "workflow_dispatch", "environment": "minka-test-" + env,
		"jti": nonce, "iat": at - 2, "nbf": at - 4, "exp": at + 240}
	for k, v := range edit {
		claims[k] = v
	}
	raw, e := json.Marshal(claims)
	if e != nil {
		t.Fatal(e)
	}
	s, e := m.signer.Sign(raw)
	if e != nil {
		t.Fatal(e)
	}
	c, e := s.CompactSerialize()
	if e != nil {
		t.Fatal(e)
	}
	return []byte(c)
}
func TestFirstUseIdentity(t *testing.T) {
	m := trialIssuerFor(t)
	p := m.key
	now := time.Now().Unix()
	valid := m.token(t, "publish", "valid", now, nil)
	if id, err := p.ValidateFirstUseIdentity(valid, "publish", fakeSource, p.Pin()); err != nil || !domain.Digest(id) {
		t.Fatal("identity not bound")
	}
	if _, err := p.ValidateFirstUseIdentity(valid, "initial", fakeSource, p.Pin()); err == nil {
		t.Fatal("crossed roles")
	}
	if _, err := p.ValidateFirstUseIdentity(valid, "publish", fakeSource, domain.Key("unknown")); err == nil {
		t.Fatal("untrusted key")
	}
	if _, err := p.checkRun(valid, "publish", fakeSource, p.Pin(), now, 102); err == nil {
		t.Fatal("crossed runs")
	}
	valid[len(valid)-10] ^= 1
	if _, err := p.ValidateFirstUseIdentity(valid, "publish", fakeSource, p.Pin()); err == nil {
		t.Fatal("signature not checked")
	}
	for field, val := range map[string]any{"iss": "https://example.invalid", "aud": "other", "sub": "repo:" + trialRepo + ":environment:minka-test-publish",
		"repository_owner": "other", "repository_owner_id": "83485108", "repository_visibility": "private", "runner_environment": "self-hosted", "job_workflow_ref": "other", "job_workflow_sha": fakeSource, "ref_type": "tag", "environment": "prod", "ref": "refs/heads/main", "repository_id": "1515739488", "repository": "other/demo", "sha": strings.Repeat("1", 40), "run_attempt": "2", "workflow_sha": strings.Repeat("a", 40), "workflow_ref": "other", "event_name": "pull_request", "exp": now, "iat": now + 30, "nbf": now + 40, "run_id": "-1", "jti": "", "ISS": "duplicate"} {
		t.Run(field, func(t *testing.T) {
			if _, err := p.check(m.token(t, "publish", "bad", now, map[string]any{field: val}), "publish", fakeSource, p.Pin(), now); err == nil {
				t.Fatal("unauthorized identity")
			}
		})
	}
}

func TestFirstUseImmutableSubject(t *testing.T) {
	m := trialIssuerFor(t)
	at := time.Now().Unix()
	for _, sub := range []string{
		"repo:obahamondev@83485107/Minka@1515739487:ref:refs/heads/codex/readiness-review",
		"repo:obahamondev@83485107/Minka@1515739488:environment:minka-test-publish",
		"repo:obahamondev@83485108/Minka@1515739487:environment:minka-test-publish",
		"repo:obahamondev/Minka:environment:minka-test-publish",
		"repo:obahamondev@83485107/Minka@1515739487:environment:minka-test-publish:extra",
	} {
		raw := m.token(t, "publish", "nonce", at, map[string]any{"sub": sub})
		if _, e := m.key.checkRun(raw, "publish", fakeSource, m.key.Pin(), at, 101); e == nil {
			t.Fatal("subject accepted")
		}
	}
}
