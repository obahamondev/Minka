package awstarget

import (
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	jose "github.com/go-jose/go-jose/v4"
	"github.com/obahamondev/Minka/internal/domain"
)

// All credentials stay outside the state machine. This verifier consumes only
// a signed compact ID token and an independently pinned issuer key. There is
// no profile lookup, discovery, role assumption or action dispatcher.
const (
	trialRef  = "refs/heads/codex/readiness-review"
	trialRepo = "obahamondev/Minka"
	// Minka was created on 2026-12-28. Require the immutable GitHub
	// subject and the signed IDs independently. No name-only fallback.
	trialNamespace = "repo:obahamondev@83485107/Minka@1515739487:environment:minka-test-"
	trialIssuer    = "https://token.actions.githubusercontent.com"
	trialWorkflow  = trialRepo + "/.github/workflows/minka-test-initial.yml@" + trialRef
	trialAccount   = "000000000000"
)

type InitialIdentity struct {
	KeyID string
	Key   *rsa.PublicKey
}

func (p InitialIdentity) Pin() string {
	if p.Key == nil || p.Key.N == nil || p.Key.N.BitLen() < 2048 || p.Key.N.BitLen() > 4096 || p.Key.E != 65537 || !domain.ID(p.KeyID) {
		return ""
	}
	return domain.Key("minka.first.issuer-key.v1", p.KeyID, x509.MarshalPKCS1PublicKey(p.Key))
}

func trialRole(env string) string {
	switch env {
	case "guard":
		return "guard-provisioner"
	case "provision":
		return "provisioner"
	case "publish":
		return "ecr-publisher"
	case "initial":
		return "initial"
	case "observe":
		return "observer"
	case "stop":
		return "stop"
	case "cleanup":
		return "cleanup"
	case "retire":
		return "guard-retirement"
	default:
		return ""
	}
}

type initialClaims struct {
	Owner                                            string `json:"repository_owner"`
	OwnerID                                          string `json:"repository_owner_id"`
	RefType                                          string `json:"ref_type"`
	Visibility                                       string `json:"repository_visibility"`
	Runner                                           string `json:"runner_environment"`
	Iss, Aud, Sub, Ref, Sha, Environment, Repository string
	RepositoryID                                     string `json:"repository_id"`
	RunID                                            string `json:"run_id"`
	Attempt                                          string `json:"run_attempt"`
	Event                                            string `json:"event_name"`
	Workflow                                         string `json:"workflow_ref"`
	Revision                                         string `json:"workflow_sha"`
	JWTID                                            string `json:"jti"`
	Iat, Nbf, Exp                                    int64
}

// An environment subject does not itself prove a branch. Verify both the
// subject and the signed ref, workflow, event and SHA. IAM trust and effective
// environment protection still require separate operator evidence.
func (p InitialIdentity) check(raw []byte, env, controller, pin string, now int64) (string, error) {
	return p.checkRun(raw, env, controller, pin, now, 0)
}

func (p InitialIdentity) checkRun(raw []byte, env, controller, pin string, now, run int64) (string, error) {
	bad := domain.ErrDenied
	if trialRole(env) == "" || !domain.SHA(controller) || len(raw) < 128 || len(raw) > 16384 || !domain.Digest(pin) || p.Pin() != pin {
		return "", bad
	}
	parts := strings.Split(string(raw), ".")
	if len(parts) != 3 {
		return "", bad
	}
	for _, v := range parts {
		b, e := base64.RawURLEncoding.Strict().DecodeString(v)
		if e != nil || len(b) == 0 || base64.RawURLEncoding.EncodeToString(b) != v {
			return "", bad
		}
	}
	var h map[string]string
	hb, _ := base64.RawURLEncoding.DecodeString(parts[0])
	if domain.Strict(hb, &h) != nil || len(h) != 3 || h["alg"] != "RS256" || h["kid"] != p.KeyID || h["typ"] != "JWT" {
		return "", bad
	}
	msg, e := jose.ParseSignedCompact(string(raw), []jose.SignatureAlgorithm{jose.RS256})
	if e != nil {
		return "", bad
	}
	body, e := msg.Verify(p.Key)
	var fields map[string]json.RawMessage
	var c initialClaims
	if e != nil || domain.Strict(body, &fields) != nil || json.Unmarshal(body, &c) != nil {
		return "", bad
	}
	for _, n := range []string{"iss", "aud", "sub", "ref", "sha", "environment", "repository", "repository_id", "repository_owner", "repository_owner_id", "repository_visibility", "runner_environment", "ref_type", "run_id", "run_attempt", "event_name", "workflow_ref", "workflow_sha", "jti", "iat", "nbf", "exp"} {
		if _, ok := fields[n]; !ok {
			return "", bad
		}
	}
	// Delegation to another workflow is outside the approved direct path.
	for k := range fields {
		if strings.EqualFold(k, "job_workflow_ref") || strings.EqualFold(k, "job_workflow_sha") {
			return "", bad
		}
	}
	id, err := strconv.ParseUint(c.RunID, 10, 63)
	name := "minka-test-" + env
	if err != nil || id == 0 || (run != 0 && int64(id) != run) || strconv.FormatUint(id, 10) != c.RunID || c.Attempt != "1" || c.Iss != trialIssuer || c.Aud != "sts.amazonaws.com" ||
		c.Sub != trialNamespace+env || c.Owner != "obahamondev" || c.OwnerID != "83485107" || c.RefType != "branch" || c.Visibility != "public" || c.Runner != "github-hosted" || c.Environment != name || c.Repository != trialRepo || c.RepositoryID != "1515739487" ||
		c.Ref != trialRef || c.Sha != controller || c.Workflow != trialWorkflow || c.Revision != controller || c.Event != "workflow_dispatch" || !domain.ID(c.JWTID) ||
		c.Nbf <= 0 || c.Nbf > now || c.Nbf > c.Exp || c.Exp <= c.Iat || c.Iat <= 0 || c.Iat > now || c.Exp <= now || c.Exp-c.Iat > 600 {
		return "", bad
	}
	return domain.Key("minka.first.oidc.v1", c.Iss, c.JWTID), nil
}

// ValidateFirstUseIdentity only returns a non-secret replay key. The caller
// still has to establish authenticated STS identity and the live fence.
func (p InitialIdentity) ValidateFirstUseIdentity(raw []byte, env, controller, pin string) (string, error) {
	return p.check(raw, env, controller, pin, time.Now().Unix())
}

// RequiredTrialSubject returns the single protected GitHub environment
// subject for review. The name-only, legacy format is not accepted here.
func RequiredTrialSubject(env string) (string, error) {
	if trialRole(env) == "" {
		return "", domain.ErrDenied
	}
	return trialNamespace + env, nil
}
