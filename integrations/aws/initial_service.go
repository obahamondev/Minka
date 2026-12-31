package awstarget

import (
	"context"
	"github.com/aws/aws-sdk-go-v2/aws"
	api "github.com/aws/aws-sdk-go-v2/service/ecs"
	ecs "github.com/aws/aws-sdk-go-v2/service/ecs/types"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/release"
	"slices"
	"strings"
)

// A strict readback, not an alternative UpdateService permit. One cold
// service and one active task require the same reviewed private topology.
func (p initialPlan) inspectInitial(ctx context.Context, t Targets, b release.Binding, phase string) (string, error) {
	if p.Account != trialAccount || p.Mode != firstECS || !t.allows(b) || b.Key() != p.Workload || b.Plan.Profile.PermitRollback ||
		b.Plan.Artifact.Digest != p.Service.Manifest || b.Destination.Account != p.Account || b.Destination.Region != p.Region || t.Fence != nil {
		return "", domain.ErrDenied
	}
	var count int32
	switch phase {
	case "zero":
	case "start", "health":
		count = 1
	default:
		return "", domain.ErrDenied
	}
	def, err := t.definition(ctx, b)
	if err != nil {
		return "", err
	}
	if aws.ToString(def.ExecutionRoleArn) != "arn:aws:iam::"+p.Account+":role/minka-test-execution" ||
		def.ContainerDefinitions[0].LogConfiguration.Options["awslogs-stream-prefix"] != p.Ticket {
		return "", domain.ErrStale
	}
	d := b.Destination
	read := func() (string, error) {
		out, e := t.ECS.DescribeServices(ctx, &api.DescribeServicesInput{Cluster: &d.Slot, Services: []string{d.Resource}})
		if e != nil || out == nil || len(out.Services) != 1 || len(out.Failures) != 0 {
			return "", domain.ErrUnknown
		}
		v := out.Services[0]
		if !serviceInMode(v, d, count, false) || aws.ToString(v.TaskDefinition) != b.Revision {
			return "", domain.ErrStale
		}
		grp := aws.ToString(v.LoadBalancers[0].TargetGroupArn)
		if !strings.HasPrefix(grp, "arn:aws:elasticloadbalancing:us-east-1:"+trialAccount+":targetgroup/minka-test-service/") {
			return "", domain.ErrStale
		}
		a := v.NetworkConfiguration.AwsvpcConfiguration
		subnets := slices.Clone(a.Subnets)
		slices.Sort(subnets)
		return domain.Key("minka.first.topology.v1", d, grp, subnets, a.SecurityGroups, b.Revision), nil
	}
	before, err := read()
	if err != nil {
		return "", err
	}
	if count == 0 {
		name := "minka-test-service"
		page, e := t.ECS.ListTasks(ctx, &api.ListTasksInput{Cluster: &d.Slot, ServiceName: &name, DesiredStatus: ecs.DesiredStatusRunning, MaxResults: aws.Int32(2)})
		if e != nil || page == nil || len(page.TaskArns) != 0 || aws.ToString(page.NextToken) != "" {
			return "", domain.ErrUnknown
		}
	} else {
		digest, e := t.running(ctx, b, b.Revision)
		if e != nil {
			return "", e
		}
		if digest != p.Service.Manifest {
			return "", domain.ErrStale
		}
	}
	after, err := read()
	if err != nil || before != after {
		return "", domain.ErrStale
	}
	return after, nil
}

func initialTaskIDs(recorded []string) string {
	ids := slices.Clone(recorded)
	slices.Sort(ids)
	return domain.Key("minka.first.tasks.v1", ids)
}

// The service receipt additionally includes STOPPED timestamps. Keep the
// independent commitment to the exact launch IDs across that clock change.
func (p initialPlan) drained(ctx context.Context, t Targets, b release.Binding, recorded []string) (ServiceStop, string, error) {
	if p.Mode != firstECS || p.Account != trialAccount || p.Workload != b.Key() || !b.Valid() || t.Fence != nil || b.Plan.Artifact.Digest != p.Service.Manifest {
		return ServiceStop{}, "", domain.ErrDenied
	}
	ids := slices.Clone(recorded)
	receipt, e := t.VerifyServiceStop(ctx, b, ids)
	if e != nil {
		return ServiceStop{}, "", e
	}
	return receipt, initialTaskIDs(ids), nil
}
