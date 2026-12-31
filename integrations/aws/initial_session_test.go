package awstarget

import (
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"github.com/obahamondev/Minka/internal/domain"
	"testing"
)

func (a *rehearsal) sts(env string) firstSessionReadback {
	role := "minka-test-" + trialRole(env)
	return firstSessionReadback{Subject: trialNamespace + env, Audience: "sts.amazonaws.com", AssumedARN: principalARN(role), AssumedID: principalID, Issued: a.now - 2, Checked: a.now, Expires: a.now + 898,
		Caller: &sts.GetCallerIdentityOutput{Account: aws.String(trialAccount), Arn: aws.String(principalARN(role)), UserId: aws.String(principalID)}}
}
func TestFirstUseAssumedRole(t *testing.T) {
	a := setupFirst(t, firstECR)
	p := a.j.p
	for _, tc := range []string{"admin", "other-account", "old", "long", "future", "expired", "wrong-audience", "cross-role", "cross-session", "unknown", "role-replaced"} {
		t.Run(tc, func(t *testing.T) {
			s := a.sts("publish")
			switch tc {
			case "admin":
				s.AssumedARN = principalARN("AccountFullAccessRole")
				s.Caller.Arn = aws.String(s.AssumedARN)
			case "other-account":
				s.Caller.Account = aws.String("111111111111")
			case "old":
				s.Checked = a.now - 31
				s.Issued = s.Checked
				s.Expires = s.Issued + 900
			case "long":
				s.Expires++
			case "future":
				s.Checked++
			case "expired":
				s.Expires = a.now
			case "wrong-audience":
				s.Audience = "other"
			case "cross-role":
				s.Subject = trialNamespace + "initial"
			case "cross-session":
				s.Caller.UserId = aws.String("AROA00000000000000001:minka")
			case "unknown":
				s.Caller = nil
			case "role-replaced":
				s.AssumedID = "AROA00000000000000001:minka"
				s.Caller.UserId = aws.String(s.AssumedID)
			}
			if _, err := p.sessionProof(s, "publish", domain.Key("token-id"), a.now); err == nil {
				t.Fatal("accepted session")
			}
		})
	}
}
