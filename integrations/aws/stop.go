package awstarget

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	api "github.com/aws/aws-sdk-go-v2/service/ecs"
	ecs "github.com/aws/aws-sdk-go-v2/service/ecs/types"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/release"
)

// ServiceStop covers the TEST service and its recorded tasks only. No ARN,
// account, URL or task logs leave the verifier. This proves neither rollback
// nor deletion of the rest of the stack (storage, network, alarms or logs).
type ServiceStop struct {
	Binding, Digest, TaskSet, State string
	Tasks                           int
	Observed                        int64
	Proof                           string
}

// VerifyServiceStop performs scoped reads only, after a separately authorized
// operator or deadline watchdog has stopped a first TEST deployment. Require
// its task ARNs from the protected launch journal, not an empty task listing.
func (t Targets) VerifyServiceStop(ctx context.Context, b release.Binding, recorded []string) (ServiceStop, error) {
	var empty ServiceStop
	if !t.allows(b) || b.Plan.Profile.Target != "ecs-fargate" || b.Plan.Profile.Environment != "staging" ||
		len(recorded) < 1 || len(recorded) > 2 {
		return empty, domain.ErrDenied
	}
	d := b.Destination
	service := strings.TrimPrefix(d.Resource, ecsPrefix(d)+"service/"+d.Slot+"/")
	ids := slices.Clone(recorded)
	slices.Sort(ids)
	for i, arn := range ids {
		id, ok := strings.CutPrefix(arn, ecsPrefix(d)+"task/"+d.Slot+"/")
		if !ok || !taskID.MatchString(id) || (i > 0 && ids[i-1] == arn) {
			return empty, domain.ErrDenied
		}
	}
	inspect := func() error {
		r, e := t.ECS.DescribeServices(ctx, &api.DescribeServicesInput{Cluster: &d.Slot, Services: []string{d.Resource}})
		if e != nil || r == nil || len(r.Failures) != 0 || len(r.Services) != 1 {
			return domain.ErrUnknown
		}
		s := r.Services[0]
		status := aws.ToString(s.Status)
		if aws.ToString(s.ServiceArn) != d.Resource || aws.ToString(s.ClusterArn) != ecsPrefix(d)+"cluster/"+d.Slot ||
			aws.ToString(s.TaskDefinition) != b.Revision || (status != "ACTIVE" && status != "INACTIVE") {
			return domain.ErrStale
		}
		if s.DesiredCount != 0 || s.PendingCount != 0 || s.RunningCount != 0 {
			return domain.ErrWait
		}
		for _, dep := range s.Deployments {
			if dep.DesiredCount != 0 || dep.PendingCount != 0 || dep.RunningCount != 0 {
				return domain.ErrWait
			}
		}
		return nil
	}
	if err := inspect(); err != nil {
		return empty, err
	}
	list, err := t.ECS.ListTasks(ctx, &api.ListTasksInput{Cluster: &d.Slot, ServiceName: &service, DesiredStatus: ecs.DesiredStatusRunning, MaxResults: aws.Int32(2)})
	if err != nil || list == nil || aws.ToString(list.NextToken) != "" {
		return empty, domain.ErrUnknown
	}
	if len(list.TaskArns) != 0 {
		return empty, domain.ErrWait
	}
	res, err := t.ECS.DescribeTasks(ctx, &api.DescribeTasksInput{Cluster: &d.Slot, Tasks: ids})
	if err != nil || res == nil || len(res.Failures) != 0 || len(res.Tasks) != len(ids) {
		return empty, domain.ErrUnknown
	}
	observed := time.Now().UTC()
	seen := map[string]int64{}
	for _, task := range res.Tasks {
		arn := aws.ToString(task.TaskArn)
		if !slices.Contains(ids, arn) || seen[arn] != 0 || aws.ToString(task.ClusterArn) != ecsPrefix(d)+"cluster/"+d.Slot ||
			aws.ToString(task.Group) != "service:"+service || aws.ToString(task.TaskDefinitionArn) != b.Revision ||
			task.LaunchType != ecs.LaunchTypeFargate || task.EnableExecuteCommand || len(task.Containers) != 1 {
			return empty, domain.ErrStale
		}
		c := task.Containers[0]
		if aws.ToString(c.Name) != d.Container || aws.ToString(c.TaskArn) != arn ||
			aws.ToString(c.Image) != b.Plan.Artifact.RegistryRef || aws.ToString(c.ImageDigest) != b.Plan.Artifact.Digest {
			return empty, domain.ErrStale
		}
		if aws.ToString(task.DesiredStatus) != "STOPPED" || aws.ToString(task.LastStatus) != "STOPPED" ||
			aws.ToString(c.LastStatus) != "STOPPED" || task.StoppedAt == nil || task.StoppedAt.Unix() <= 0 ||
			task.StoppedAt.After(observed) {
			return empty, domain.ErrWait
		}
		seen[arn] = task.StoppedAt.Unix()
	}
	if err := inspect(); err != nil {
		return empty, err
	}
	r := ServiceStop{Binding: b.Key(), Digest: b.Plan.Artifact.Digest, TaskSet: domain.Key(seen), State: "service_stopped", Tasks: len(seen), Observed: observed.Unix()}
	r.Proof = domain.Key("minka.aws.test-stop.v1", r)
	return r, nil
}
