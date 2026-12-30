package main

// Offline, account-neutral CDK preview. Deliberately separate from define()
// and the deployable evidence stack. No VPC lookups, publishing or SDK calls.
// The review rule deliberately rejects every CloudFormation application.
import (
	"github.com/aws/aws-cdk-go/awscdk/v2"
	"github.com/aws/jsii-runtime-go"
)

type props = map[string]any

func ref(name string) props { return props{"Ref": name} }
func sub(s string) props    { return props{"Fn::Sub": s} }
func reviewStack(app awscdk.App, service bool) awscdk.Stack {
	name := "MinkaCheckPlan"
	purpose := "validation"
	if service {
		name = "MinkaServicePlan"
		purpose = "service"
	}
	stack := awscdk.NewStack(app, jsii.String(name), &awscdk.StackProps{
		Description:           jsii.String("Minka offline " + purpose + " review. No activation, publishing or cost authority."),
		TerminationProtection: jsii.Bool(true),
	})
	param := func(id, pattern string) {
		p := awscdk.NewCfnParameter(stack, jsii.String(id), &awscdk.CfnParameterProps{Type: jsii.String("String"), AllowedPattern: jsii.String(pattern)})
		p.OverrideLogicalId(jsii.String(id))
	}
	param("Repository", "^minka-[a-z0-9-]{2,50}$")
	param("ManifestDigest", "^sha256:[a-f0-9]{64}$")
	param("Candidate", "^[a-f0-9]{40}$")
	param("Ticket", "^[A-Z][A-Z0-9]{1,12}-[1-9][0-9]{0,8}$")
	param("Design", "^sha256:[a-f0-9]{64}$")
	param("ClusterName", "^minka-[a-z0-9-]{2,50}$")
	param("SubnetA", "^subnet-[a-f0-9]{17}$")
	param("SubnetB", "^subnet-[a-f0-9]{17}$")
	param("SecurityGroup", "^sg-[a-f0-9]{17}$")
	rule := awscdk.NewCfnRule(stack, jsii.String("NoExecution"), &awscdk.CfnRuleProps{Assertions: &[]*awscdk.CfnRuleAssertion{
		{Assert: awscdk.Fn_ConditionEquals(jsii.String("preview"), jsii.String("authorized")), AssertDescription: jsii.String("Offline review only. This assembly is not an executable change set.")},
	}})
	rule.OverrideLogicalId(jsii.String("NoExecution"))
	tags := []props{{"Key": "Application", "Value": "minka"}, {"Key": "Environment", "Value": "review"}, {"Key": "Purpose", "Value": purpose},
		{"Key": "Ticket", "Value": ref("Ticket")}, {"Key": "Candidate", "Value": ref("Candidate")}, {"Key": "Design", "Value": ref("Design")}}
	resource := func(id, kind string, p props) {
		p["Tags"] = tags
		r := awscdk.NewCfnResource(stack, jsii.String(id), &awscdk.CfnResourceProps{Type: jsii.String(kind), Properties: &p})
		r.OverrideLogicalId(jsii.String(id))
	}
	// No task credentials, inline secret values, GitHub trust, broad ECR
	// grants, log group creation or write access to the registry.
	trust := props{"Effect": "Allow", "Principal": props{"Service": "ecs-tasks.amazonaws.com"}, "Action": "sts:AssumeRole",
		"Condition": props{"StringEquals": props{"aws:SourceAccount": ref("AWS::AccountId")},
			"ArnLike": props{"aws:SourceArn": sub("arn:${AWS::Partition}:ecs:${AWS::Region}:${AWS::AccountId}:*")}}}
	pull := []props{
		{"Effect": "Allow", "Action": "ecr:GetAuthorizationToken", "Resource": "*"},
		{"Effect": "Allow", "Action": []string{"ecr:BatchGetImage", "ecr:GetDownloadUrlForLayer", "ecr:BatchCheckLayerAvailability"}, "Resource": sub("arn:${AWS::Partition}:ecr:${AWS::Region}:${AWS::AccountId}:repository/${Repository}")},
		{"Effect": "Allow", "Action": []string{"logs:CreateLogStream", "logs:PutLogEvents"}, "Resource": sub("arn:${AWS::Partition}:logs:${AWS::Region}:${AWS::AccountId}:log-group:/minka/review/" + purpose + ":log-stream:${Ticket}/" + purpose + "/*")},
	}
	resource("ExecutionRole", "AWS::IAM::Role", props{
		"AssumeRolePolicyDocument": props{"Version": "2012-10-17", "Statement": []props{trust}},
		"Policies":                 []props{{"PolicyName": "PullAndLog", "PolicyDocument": props{"Version": "2012-10-17", "Statement": pull}}},
	})
	container := props{
		"Name": purpose, "Image": sub("${AWS::AccountId}.dkr.ecr.${AWS::Region}.${AWS::URLSuffix}/${Repository}@${ManifestDigest}"),
		"Essential": true, "User": "65532:65532", "ReadonlyRootFilesystem": true, "Privileged": false,
		"LinuxParameters": props{"Capabilities": props{"Drop": []string{"ALL"}}},
		"LogConfiguration": props{"LogDriver": "awslogs", "Options": props{
			"awslogs-region": ref("AWS::Region"), "awslogs-group": "/minka/review/" + purpose, "awslogs-stream-prefix": ref("Ticket"), "mode": "non-blocking", "max-buffer-size": "4m"}},
	}
	if service {
		// A different, long-lived image is mandatory. A QA task cannot serve
		// traffic, and the local controller's inherited socket is never exposed.
		container["HealthCheck"] = props{"Command": []string{"CMD", "/service", "check"}, "Interval": 15, "Retries": 3, "Timeout": 4, "StartPeriod": 15}
		container["PortMappings"] = []props{{"ContainerPort": 8080, "Protocol": "tcp"}}
	} else {
		container["EntryPoint"] = []string{"/verify"}
		container["Command"] = []string{"-test.v", "-test.count=1", "-test.timeout=30s"}
	}
	resource("Task", "AWS::ECS::TaskDefinition", props{
		"Family": "minka-review-" + purpose, "Cpu": "256", "Memory": "512", "NetworkMode": "awsvpc", "RequiresCompatibilities": []string{"FARGATE"},
		"RuntimePlatform":  props{"CpuArchitecture": "ARM64", "OperatingSystemFamily": "LINUX"},
		"ExecutionRoleArn": props{"Fn::GetAtt": []string{"ExecutionRole", "Arn"}}, "ContainerDefinitions": []props{container},
	})
	net := props{"AwsvpcConfiguration": props{"AssignPublicIp": "DISABLED", "Subnets": []props{ref("SubnetA"), ref("SubnetB")}, "SecurityGroups": []props{ref("SecurityGroup")}}}
	if service {
		param("TargetGroup", "^targetgroup/minka-[a-z0-9-]{2,24}/[a-f0-9]{16}$")
		resource("Service", "AWS::ECS::Service", props{
			"Cluster": ref("ClusterName"), "TaskDefinition": ref("Task"), "LaunchType": "FARGATE", "PlatformVersion": "1.4.0",
			"DesiredCount": 1, "EnableExecuteCommand": false, "PropagateTags": "TASK_DEFINITION",
			"NetworkConfiguration": net, "HealthCheckGracePeriodSeconds": 45,
			"LoadBalancers":           []props{{"ContainerName": purpose, "ContainerPort": 8080, "TargetGroupArn": sub("arn:${AWS::Partition}:elasticloadbalancing:${AWS::Region}:${AWS::AccountId}:${TargetGroup}")}},
			"DeploymentController":    props{"Type": "ECS"},
			"DeploymentConfiguration": props{"MinimumHealthyPercent": 100, "MaximumPercent": 200, "DeploymentCircuitBreaker": props{"Enable": true, "Rollback": true}},
		})
	} else {
		// A task definition does not bind its network. Keep a visible spec for
		// the future trusted runner, with no RunTask permission or API in this app.
		stack.AddMetadata(jsii.String("RunTaskPrerequisites"), props{"Cluster": ref("ClusterName"), "NetworkConfiguration": net,
			"EnableExecuteCommand": false, "PlatformVersion": "1.4.0", "Count": 1, "LaunchType": "FARGATE", "TimeoutSeconds": 180})
	}
	return stack
}
