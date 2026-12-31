package awstarget

import (
	"context"
	"regexp"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"github.com/obahamondev/Minka/internal/domain"
)

var sessionID = regexp.MustCompile("^AROA[A-Z0-9]{17}:minka$")

// Build STS with the exact SDK client's provider and HTTP transport. No
// profile loading, role chaining or fallback to ambient credentials. STS
// proves the principal, not the OIDC claims, the price or the live fence.
// The separate authority still has to verify those on every mutation.
func (g gate) confirmPrincipal(ctx context.Context, region string, provider aws.CredentialsProvider, client aws.HTTPClient) error {
	if region != g.intent.Region || client == nil {
		return domain.ErrDenied
	}
	cfg := aws.Config{Region: region, Credentials: provider, HTTPClient: client, RetryMaxAttempts: 1}
	out, err := sts.NewFromConfig(cfg).GetCallerIdentity(ctx, &sts.GetCallerIdentityInput{})
	if err != nil || out == nil {
		return domain.ErrUnknown
	}
	a, w := g.intent.Account, g.grant.Identity
	role, ok := strings.CutPrefix(w.Role, "arn:aws:iam::"+a+":role/")
	arn, id := aws.ToString(out.Arn), aws.ToString(out.UserId)
	if !ok || aws.ToString(out.Account) != a || !sessionID.MatchString(id) ||
		arn != "arn:aws:sts::"+a+":assumed-role/"+role+"/minka" ||
		w.Principal != domain.Key("minka.sts.principal.v1", a, arn, id) {
		return domain.ErrDenied
	}
	return g.current(ctx)
}
