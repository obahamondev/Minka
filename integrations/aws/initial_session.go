package awstarget

import (
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"github.com/obahamondev/Minka/internal/domain"
)

// Only metadata from the protected broker crosses this boundary. The broker
// must use GetCallerIdentity from the same ephemeral client. A signed JWT or
// an environment name alone cannot establish which AWS principal was used.
type firstSessionReadback struct {
	Subject, Audience, AssumedARN, AssumedID string
	Issued, Checked, Expires                 int64
	Caller                                   *sts.GetCallerIdentityOutput
}

type firstSessionProof struct {
	Principal, Binding       string
	Issued, Checked, Expires int64
}

func (p initialPlan) sessionScope(f firstSessionProof, env, claim string) string {
	return domain.Key("minka.first.session.v1", p.subject(), env, trialRole(env), claim, f.Principal, f.Issued, f.Checked, f.Expires)
}
func (p initialPlan) acceptSession(f firstSessionProof, env, claim string, now int64) bool {
	return trialRole(env) != "" && domain.Digest(claim) && domain.Digest(f.Principal) && f.Issued > 0 &&
		f.Checked >= f.Issued && f.Checked <= now && now-f.Checked <= 30 && now < f.Expires && f.Expires-f.Issued <= 900 &&
		(env != "publish" || f.Principal == p.Publisher) && f.Binding == p.sessionScope(f, env, claim)
}
func (p initialPlan) sessionProof(s firstSessionReadback, env, claim string, now int64) (firstSessionProof, error) {
	var z firstSessionProof
	want := "arn:aws:sts::" + trialAccount + ":assumed-role/minka-test-" + trialRole(env) + "/minka"
	if p.Account != trialAccount || p.Region != initialRegion || s.Subject != trialNamespace+env || s.Audience != "sts.amazonaws.com" ||
		s.Caller == nil || s.AssumedARN != want || !sessionID.MatchString(s.AssumedID) || aws.ToString(s.Caller.Account) != p.Account ||
		aws.ToString(s.Caller.Arn) != want || aws.ToString(s.Caller.UserId) != s.AssumedID {
		return z, domain.ErrDenied
	}
	f := firstSessionProof{Principal: domain.Key("minka.sts.principal.v1", p.Account, want, s.AssumedID), Issued: s.Issued, Checked: s.Checked, Expires: s.Expires}
	f.Binding = p.sessionScope(f, env, claim)
	if !p.acceptSession(f, env, claim, now) {
		return z, domain.ErrStale
	}
	return f, nil
}
