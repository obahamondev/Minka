package awstarget

import (
	"regexp"
	"slices"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	ecs "github.com/aws/aws-sdk-go-v2/service/ecs/types"
	"github.com/obahamondev/Minka/internal/release"
)

var (
	ecsName     = regexp.MustCompile("^[a-zA-Z0-9_-]{1,255}$")
	taskVersion = regexp.MustCompile("^[a-zA-Z0-9_-]{1,255}:[1-9][0-9]*$")
	subnetID    = regexp.MustCompile("^subnet-[a-f0-9]{17}$")
	groupID     = regexp.MustCompile("^sg-[a-f0-9]{17}$")
	targetGroup = regexp.MustCompile("^minka-[a-z0-9-]{2,24}/[a-f0-9]{16}$")
	logPrefix   = regexp.MustCompile("^[A-Z][A-Z0-9]{1,12}-[1-9][0-9]{0,8}$")
)

func ecsPrefix(d release.Destination) string {
	return "arn:aws:ecs:" + d.Region + ":" + d.Account + ":"
}

func taskIn(d release.Destination, task string) bool {
	suffix, ok := strings.CutPrefix(task, ecsPrefix(d)+"task-definition/")
	return ok && taskVersion.MatchString(suffix)
}

func serviceIn(d release.Destination) bool {
	name, ok := strings.CutPrefix(d.Resource, ecsPrefix(d)+"service/"+d.Slot+"/")
	return ok && ecsName.MatchString(name) && ecsName.MatchString(d.Slot) && ecsName.MatchString(d.Container)
}

// This adapter accepts only the narrow service shape reviewed in infra/cdk.
// A task ARN and image alone cannot attest IAM policy, routes or spend.
// Those require the operator's separate infrastructure review and permit.
func reviewedTask(t *ecs.TaskDefinition, v release.Binding) bool {
	d := v.Destination
	if t == nil || t.Status != ecs.TaskDefinitionStatusActive || t.NetworkMode != ecs.NetworkModeAwsvpc ||
		!slices.Equal(t.RequiresCompatibilities, []ecs.Compatibility{ecs.CompatibilityFargate}) ||
		t.RuntimePlatform == nil || t.RuntimePlatform.CpuArchitecture != ecs.CPUArchitectureArm64 ||
		t.RuntimePlatform.OperatingSystemFamily != ecs.OSFamilyLinux ||
		aws.ToString(t.Cpu) != "256" || aws.ToString(t.Memory) != "512" ||
		aws.ToString(t.TaskRoleArn) != "" || len(t.Volumes) != 0 || len(t.ContainerDefinitions) != 1 ||
		aws.ToBool(t.EnableFaultInjection) || t.ProxyConfiguration != nil || t.PidMode != "" || t.IpcMode != "" ||
		t.EphemeralStorage != nil || t.TrustedExecutionConfiguration != nil || len(t.PlacementConstraints)+len(t.InferenceAccelerators) != 0 {
		return false
	}
	role, ok := strings.CutPrefix(aws.ToString(t.ExecutionRoleArn), "arn:aws:iam::"+d.Account+":role/")
	if !ok || !ecsName.MatchString(role) {
		return false
	}
	c := t.ContainerDefinitions[0]
	if aws.ToString(c.Name) != d.Container || aws.ToString(c.Image) != v.Plan.Artifact.RegistryRef ||
		!aws.ToBool(c.Essential) || aws.ToBool(c.Privileged) || !aws.ToBool(c.ReadonlyRootFilesystem) ||
		aws.ToString(c.User) != "65532:65532" || len(c.MountPoints)+len(c.VolumesFrom)+len(c.Secrets)+
		len(c.Environment)+len(c.EnvironmentFiles)+len(c.Command)+len(c.EntryPoint) != 0 ||
		c.RepositoryCredentials != nil || c.LinuxParameters == nil || c.LinuxParameters.Capabilities == nil ||
		aws.ToBool(c.Interactive) || aws.ToBool(c.PseudoTerminal) || aws.ToBool(c.DisableNetworking) ||
		c.FirelensConfiguration != nil || c.RestartPolicy != nil || c.Hostname != nil || c.WorkingDirectory != nil ||
		c.VersionConsistency == ecs.VersionConsistencyDisabled || len(c.PortMappings) != 1 ||
		len(c.CredentialSpecs)+len(c.DockerSecurityOptions)+len(c.DockerLabels)+len(c.ExtraHosts)+len(c.DnsSearchDomains)+
			len(c.DnsServers)+len(c.Links)+len(c.SystemControls)+len(c.ResourceRequirements)+len(c.Ulimits)+len(c.DependsOn) != 0 {
		return false
	}
	params := c.LinuxParameters
	if aws.ToBool(params.InitProcessEnabled) || len(params.Devices)+len(params.Tmpfs) != 0 ||
		params.SharedMemorySize != nil || params.MaxSwap != nil || params.Swappiness != nil {
		return false
	}
	capabilities := params.Capabilities
	port := c.PortMappings[0]
	log := c.LogConfiguration
	return len(capabilities.Add) == 0 && slices.Equal(capabilities.Drop, []string{"ALL"}) &&
		c.HealthCheck != nil && slices.Equal(c.HealthCheck.Command, []string{"CMD", "/service", "check"}) &&
		aws.ToInt32(c.HealthCheck.Interval) == 15 && aws.ToInt32(c.HealthCheck.Retries) == 3 &&
		aws.ToInt32(c.HealthCheck.Timeout) == 4 && aws.ToInt32(c.HealthCheck.StartPeriod) == 15 &&
		aws.ToInt32(port.ContainerPort) == 8080 && (port.HostPort == nil || *port.HostPort == 8080) &&
		port.Protocol == ecs.TransportProtocolTcp && port.AppProtocol == "" && port.ContainerPortRange == nil &&
		log != nil && log.LogDriver == ecs.LogDriverAwslogs && len(log.SecretOptions) == 0 &&
		log.Options["awslogs-region"] == d.Region && log.Options["awslogs-group"] == "/minka/review/service" &&
		logPrefix.MatchString(log.Options["awslogs-stream-prefix"]) && log.Options["mode"] == "non-blocking" &&
		log.Options["max-buffer-size"] == "4m" && len(log.Options) == 5
}

// The service and the primary deployment can temporarily report different
// networks. Refuse to infer a successful rollout from the service alone.
func sameNetwork(active, want *ecs.NetworkConfiguration) bool {
	if active == nil || want == nil || active.AwsvpcConfiguration == nil || want.AwsvpcConfiguration == nil {
		return false
	}
	a, b := active.AwsvpcConfiguration, want.AwsvpcConfiguration
	return a.AssignPublicIp == ecs.AssignPublicIpDisabled && b.AssignPublicIp == ecs.AssignPublicIpDisabled &&
		len(a.Subnets) == 2 && len(b.Subnets) == 2 && b.Subnets[0] != b.Subnets[1] &&
		slices.Contains(a.Subnets, b.Subnets[0]) && slices.Contains(a.Subnets, b.Subnets[1]) &&
		len(a.SecurityGroups) == 1 && slices.Equal(a.SecurityGroups, b.SecurityGroups)
}

// A steady count can still describe a deployment that failed or rolled back.
// Require the single primary to have completed with the reported task revision.
func stableService(s ecs.Service, d release.Destination) bool {
	if aws.ToString(s.ServiceArn) != d.Resource || aws.ToString(s.ClusterArn) != ecsPrefix(d)+"cluster/"+d.Slot ||
		aws.ToString(s.Status) != "ACTIVE" || !taskIn(d, aws.ToString(s.TaskDefinition)) ||
		s.LaunchType != ecs.LaunchTypeFargate || aws.ToString(s.PlatformVersion) != "1.4.0" ||
		s.EnableExecuteCommand || s.PendingCount != 0 || s.DesiredCount != 1 || s.RunningCount != 1 ||
		len(s.Deployments) != 1 || s.NetworkConfiguration == nil || s.NetworkConfiguration.AwsvpcConfiguration == nil ||
		s.DeploymentController == nil || s.DeploymentController.Type != ecs.DeploymentControllerTypeEcs ||
		s.DeploymentConfiguration == nil || s.DeploymentConfiguration.DeploymentCircuitBreaker == nil ||
		len(s.LoadBalancers) != 1 || s.SchedulingStrategy != ecs.SchedulingStrategyReplica ||
		s.PropagateTags != ecs.PropagateTagsTaskDefinition || aws.ToInt32(s.HealthCheckGracePeriodSeconds) != 45 ||
		len(s.CapacityProviderStrategy)+len(s.PlacementConstraints)+len(s.PlacementStrategy)+len(s.ServiceRegistries)+len(s.TaskSets) != 0 {
		return false
	}
	roll := s.DeploymentConfiguration
	if aws.ToInt32(roll.MinimumHealthyPercent) != 100 || aws.ToInt32(roll.MaximumPercent) != 200 ||
		(roll.Strategy != "" && roll.Strategy != ecs.DeploymentStrategyRolling) ||
		roll.CanaryConfiguration != nil || roll.LinearConfiguration != nil || len(roll.LifecycleHooks) != 0 {
		return false
	}
	network := s.NetworkConfiguration.AwsvpcConfiguration
	guard := s.DeploymentConfiguration.DeploymentCircuitBreaker
	lb := s.LoadBalancers[0]
	group, bound := strings.CutPrefix(aws.ToString(lb.TargetGroupArn), "arn:aws:elasticloadbalancing:"+d.Region+":"+d.Account+":targetgroup/")
	primary := s.Deployments[0]
	return network.AssignPublicIp == ecs.AssignPublicIpDisabled && len(network.Subnets) == 2 &&
		subnetID.MatchString(network.Subnets[0]) && subnetID.MatchString(network.Subnets[1]) &&
		network.Subnets[0] != network.Subnets[1] && len(network.SecurityGroups) == 1 && groupID.MatchString(network.SecurityGroups[0]) &&
		guard.Enable && guard.Rollback && lb.AdvancedConfiguration == nil && lb.LoadBalancerName == nil &&
		aws.ToString(lb.ContainerName) == d.Container &&
		aws.ToInt32(lb.ContainerPort) == 8080 && bound && targetGroup.MatchString(group) &&
		aws.ToString(primary.Status) == "PRIMARY" && primary.RolloutState == ecs.DeploymentRolloutStateCompleted &&
		aws.ToString(primary.TaskDefinition) == aws.ToString(s.TaskDefinition) &&
		primary.DesiredCount == 1 && primary.RunningCount == 1 && primary.PendingCount == 0 && primary.FailedTasks == 0 &&
		primary.LaunchType == s.LaunchType && aws.ToString(primary.PlatformVersion) == aws.ToString(s.PlatformVersion) &&
		sameNetwork(primary.NetworkConfiguration, s.NetworkConfiguration) &&
		len(primary.CapacityProviderStrategy)+len(primary.ServiceConnectResources)+len(primary.VolumeConfigurations)+len(primary.VpcLatticeConfigurations) == 0 &&
		(primary.ServiceConnectConfiguration == nil || !primary.ServiceConnectConfiguration.Enabled)
}
