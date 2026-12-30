package awstarget

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"regexp"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecs"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/release"
)

// Targets selects already provisioned task definitions or Lambda versions.
// The controller checks actual provider state before and after mutation.
type Targets struct {
	ECS             *ecs.Client
	Lambda          *lambda.Client
	Account, Region string
}

var _ release.Driver = Targets{}

func (t Targets) allows(v release.Binding) bool {
	d := v.Destination
	if !v.Valid() || d.Region != t.Region || d.Account != t.Account || !accountID.MatchString(t.Account) || !regionID.MatchString(t.Region) || !domain.ID(d.Slot) {
		return false
	}
	if v.Plan.Artifact.Type == "oci" {
		if _, ok := ecrRepository(d.Account, d.Region, v.Plan.Profile.Registry); !ok {
			return false
		}
	}
	switch v.Plan.Profile.Target {
	case "ecs-fargate":
		return t.ECS != nil && t.ECS.Options().Region == t.Region && serviceIn(d) && taskIn(d, v.Revision)
	case "lambda":
		return t.Lambda != nil && t.Lambda.Options().Region == t.Region && strings.HasPrefix(d.Resource, "arn:aws:lambda:"+t.Region+":"+t.Account+":function:") && regexp.MustCompile("^[1-9][0-9]*$").MatchString(v.Revision)
	}
	return false
}
func (t Targets) Check(ctx context.Context, v release.Binding) error {
	if !t.allows(v) {
		return domain.ErrDenied
	}
	d, a := v.Destination, v.Plan.Artifact
	if v.Plan.Profile.Target == "ecs-fargate" {
		r, e := t.ECS.DescribeTaskDefinition(ctx, &ecs.DescribeTaskDefinitionInput{TaskDefinition: &v.Revision})
		if e != nil || r.TaskDefinition == nil || aws.ToString(r.TaskDefinition.TaskDefinitionArn) != v.Revision {
			return domain.ErrUnknown
		}
		if !reviewedTask(r.TaskDefinition, v) {
			return domain.ErrStale
		}
		return nil
	}
	r, e := t.Lambda.GetFunction(ctx, &lambda.GetFunctionInput{FunctionName: &d.Resource, Qualifier: &v.Revision})
	if e != nil || r.Configuration == nil || aws.ToString(r.Configuration.Version) != v.Revision {
		return domain.ErrUnknown
	}
	if a.Type == "oci" && r.Code != nil && aws.ToString(r.Code.ResolvedImageUri) == a.RegistryRef {
		return nil
	}
	hash, e := base64.StdEncoding.DecodeString(aws.ToString(r.Configuration.CodeSha256))
	if a.Type == "lambda_zip" && e == nil && "sha256:"+hex.EncodeToString(hash) == a.Digest {
		return nil
	}
	return domain.ErrStale
}
func (t Targets) Current(ctx context.Context, v release.Binding) (string, error) {
	if !t.allows(v) {
		return "", domain.ErrDenied
	}
	d := v.Destination
	if v.Plan.Profile.Target == "ecs-fargate" {
		r, e := t.ECS.DescribeServices(ctx, &ecs.DescribeServicesInput{Cluster: &d.Slot, Services: []string{d.Resource}})
		if e != nil || len(r.Failures) != 0 || len(r.Services) != 1 {
			return "", domain.ErrUnknown
		}
		s := r.Services[0]
		if !stableService(s, d) {
			return "", domain.ErrUnknown
		}
		return aws.ToString(s.TaskDefinition), nil
	}
	r, e := t.Lambda.GetAlias(ctx, &lambda.GetAliasInput{FunctionName: &d.Resource, Name: &d.Slot})
	if e != nil || r.RoutingConfig != nil && len(r.RoutingConfig.AdditionalVersionWeights) > 0 {
		return "", domain.ErrUnknown
	}
	return aws.ToString(r.FunctionVersion), nil
}
func (t Targets) Apply(ctx context.Context, v release.Binding, key string, rollback bool) error {
	if !domain.Digest(key) {
		return domain.ErrDenied
	}
	if e := t.Check(ctx, v); e != nil {
		return e
	}
	d := v.Destination
	if v.Plan.Profile.Target == "ecs-fargate" {
		current, e := t.Current(ctx, v)
		if e != nil || current == v.Revision {
			return e
		}
		_, e = t.ECS.UpdateService(ctx, &ecs.UpdateServiceInput{Cluster: &d.Slot, Service: &d.Resource, TaskDefinition: &v.Revision},
			func(o *ecs.Options) { o.RetryMaxAttempts = 1 })
		if e != nil {
			return domain.ErrUnknown
		}
		return nil
	}
	current, e := t.Lambda.GetAlias(ctx, &lambda.GetAliasInput{FunctionName: &d.Resource, Name: &d.Slot})
	if e != nil || current.RevisionId == nil || current.RoutingConfig != nil && len(current.RoutingConfig.AdditionalVersionWeights) > 0 {
		return domain.ErrDenied
	}
	_, e = t.Lambda.UpdateAlias(ctx, &lambda.UpdateAliasInput{FunctionName: &d.Resource, Name: &d.Slot, FunctionVersion: &v.Revision, RevisionId: current.RevisionId})
	if e != nil {
		return domain.ErrUnknown
	}
	return nil
}
