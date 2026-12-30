package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/aws/aws-cdk-go/awscdk/v2"
	"github.com/aws/jsii-runtime-go"
)

// Assert properties of the actual synthesized templates. Use exact, narrow
// grants. Finding one expected action in a broader policy would not suffice.
func reviewContract(template props, service bool) error {
	field := func(x any, k string) any { m, _ := x.(props); return m[k] }
	only := func(x any) any {
		a, _ := x.([]any)
		if len(a) == 1 {
			return a[0]
		}
		return nil
	}
	matches := func(a, b any) bool {
		l, e := json.Marshal(a)
		r, f := json.Marshal(b)
		return e == nil && f == nil && string(l) == string(r)
	}
	assertion := only(field(field(template["Rules"], "NoExecution"), "Assertions"))
	if !matches(field(assertion, "Assert"), props{"Fn::Equals": []string{"preview", "authorized"}}) {
		return fmt.Errorf("missing hard execution block")
	}
	resources, _ := template["Resources"].(props)
	purpose, count := "validation", 2
	if service {
		purpose, count = "service", 3
	}
	if len(resources) != count {
		return fmt.Errorf("resource count %d", len(resources))
	}
	resource := func(id, kind string) props {
		if field(resources[id], "Type") != kind {
			return nil
		}
		p, _ := field(resources[id], "Properties").(props)
		if !matches(p["Tags"], []props{{"Key": "Application", "Value": "minka"}, {"Key": "Environment", "Value": "review"}, {"Key": "Purpose", "Value": purpose}, {"Key": "Ticket", "Value": ref("Ticket")}, {"Key": "Candidate", "Value": ref("Candidate")}, {"Key": "Design", "Value": ref("Design")}}) {
			return nil
		}
		return p
	}
	role := resource("ExecutionRole", "AWS::IAM::Role")
	trust := only(field(role["AssumeRolePolicyDocument"], "Statement"))
	if !matches(trust, props{
		"Action": "sts:AssumeRole", "Effect": "Allow", "Principal": props{"Service": "ecs-tasks.amazonaws.com"},
		"Condition": props{"ArnLike": props{"aws:SourceArn": sub("arn:${AWS::Partition}:ecs:${AWS::Region}:${AWS::AccountId}:*")}, "StringEquals": props{"aws:SourceAccount": ref("AWS::AccountId")}}}) {
		return fmt.Errorf("execution trust")
	}
	statements := field(field(only(role["Policies"]), "PolicyDocument"), "Statement")
	if len(role) != 3 || !matches(statements, []props{
		{"Action": "ecr:GetAuthorizationToken", "Effect": "Allow", "Resource": "*"},
		{"Action": []string{"ecr:BatchGetImage", "ecr:GetDownloadUrlForLayer", "ecr:BatchCheckLayerAvailability"}, "Effect": "Allow", "Resource": sub("arn:${AWS::Partition}:ecr:${AWS::Region}:${AWS::AccountId}:repository/${Repository}")},
		{"Action": []string{"logs:CreateLogStream", "logs:PutLogEvents"}, "Effect": "Allow", "Resource": sub("arn:${AWS::Partition}:logs:${AWS::Region}:${AWS::AccountId}:log-group:/minka/review/" + purpose + ":log-stream:${Ticket}/" + purpose + "/*")},
	}) {
		return fmt.Errorf("unexpected role grants")
	}
	task := resource("Task", "AWS::ECS::TaskDefinition")
	if task["Cpu"] != "256" || task["Memory"] != "512" || task["NetworkMode"] != "awsvpc" ||
		!matches(task["RequiresCompatibilities"], []string{"FARGATE"}) || !matches(task["RuntimePlatform"], props{"CpuArchitecture": "ARM64", "OperatingSystemFamily": "LINUX"}) ||
		!matches(task["ExecutionRoleArn"], props{"Fn::GetAtt": []string{"ExecutionRole", "Arn"}}) || task["TaskRoleArn"] != nil || task["Volumes"] != nil {
		return fmt.Errorf("task policy")
	}
	container, _ := only(task["ContainerDefinitions"]).(props)
	if !matches(container["Image"], sub("${AWS::AccountId}.dkr.ecr.${AWS::Region}.${AWS::URLSuffix}/${Repository}@${ManifestDigest}")) ||
		field(field(template["Parameters"], "ManifestDigest"), "AllowedPattern") != "^sha256:[a-f0-9]{64}$" || container["Name"] != purpose ||
		container["Essential"] != true || container["ReadonlyRootFilesystem"] != true || container["User"] != "65532:65532" || container["Privileged"] != false ||
		container["Secrets"] != nil || container["Environment"] != nil || container["EnvironmentFiles"] != nil || container["MountPoints"] != nil ||
		!matches(container["LinuxParameters"], props{"Capabilities": props{"Drop": []string{"ALL"}}}) ||
		field(field(container["LogConfiguration"], "Options"), "awslogs-group") != "/minka/review/"+purpose {
		return fmt.Errorf("container policy")
	}
	runner, _ := field(template["Metadata"], "RunTaskPrerequisites").(props)
	if service {
		runner = resource("Service", "AWS::ECS::Service")
		if !matches(field(runner["DeploymentConfiguration"], "DeploymentCircuitBreaker"), props{"Enable": true, "Rollback": true}) ||
			!matches(field(container["HealthCheck"], "Command"), []string{"CMD", "/service", "check"}) ||
			!matches(runner["TaskDefinition"], ref("Task")) || field(only(runner["LoadBalancers"]), "ContainerName") != "service" ||
			!matches(field(only(container["PortMappings"]), "ContainerPort"), 8080) || !matches(runner["DesiredCount"], 1) {
			return fmt.Errorf("service health or rollback")
		}
	} else if !matches(container["EntryPoint"], []string{"/verify"}) || !matches(container["Command"], []string{"-test.v", "-test.count=1", "-test.timeout=30s"}) ||
		container["PortMappings"] != nil || !matches(runner["TimeoutSeconds"], 180) || !matches(runner["Count"], 1) {
		return fmt.Errorf("one-shot policy")
	}
	if runner["EnableExecuteCommand"] != false || runner["LaunchType"] != "FARGATE" || runner["PlatformVersion"] != "1.4.0" || !matches(runner["Cluster"], ref("ClusterName")) ||
		!matches(field(runner["NetworkConfiguration"], "AwsvpcConfiguration"), props{"AssignPublicIp": "DISABLED", "SecurityGroups": []props{ref("SecurityGroup")}, "Subnets": []props{ref("SubnetA"), ref("SubnetB")}}) {
		return fmt.Errorf("network policy")
	}
	return nil
}

func TestOfflineRuntime(t *testing.T) {
	defer jsii.Close()
	dir := t.TempDir()
	app := awscdk.NewApp(&awscdk.AppProps{Outdir: jsii.String(dir), AutoSynth: jsii.Bool(false), AnalyticsReporting: jsii.Bool(false)})
	reviewStack(app, false)
	reviewStack(app, true)
	app.Synth(nil)
	for _, bundle := range []struct {
		filename, label string
		service         bool
	}{{"MinkaCheckPlan", "CHECK", false}, {"MinkaServicePlan", "SERVICE", true}} {
		raw, err := os.ReadFile(filepath.Join(dir, bundle.filename+".template.json"))
		if err != nil {
			t.Fatal(err)
		}
		parse := func() props {
			var v props
			if err := json.Unmarshal(raw, &v); err != nil {
				t.Fatal(err)
			}
			return v
		}
		doc := parse()
		if err := reviewContract(doc, bundle.service); err != nil {
			t.Fatal(bundle.label, err)
		}
		stable, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		// CI copies the validated, account-neutral artifact out of the read-only
		// container via stdout. No writable bind mounts are used.
		fmt.Printf("MINKA_%s_PLAN_SHA256=%x\n", bundle.label, sha256.Sum256(stable))
		fmt.Printf("MINKA_%s_PLAN_BYTES=%s\n", bundle.label, base64.StdEncoding.EncodeToString(stable))
		for _, mutation := range []string{"ip", "role", "privileged", "approval", "image", "rollback"} {
			changed := parse()
			resources := changed["Resources"].(props)
			p := func(name string) props { return resources[name].(props)["Properties"].(props) }
			container := p("Task")["ContainerDefinitions"].([]any)[0].(props)
			switch mutation {
			case "ip":
				var host props
				if bundle.service {
					host = p("Service")
				} else {
					host = changed["Metadata"].(props)["RunTaskPrerequisites"].(props)
				}
				host["NetworkConfiguration"].(props)["AwsvpcConfiguration"].(props)["AssignPublicIp"] = "ENABLED"
			case "role":
				p("ExecutionRole")["ManagedPolicyArns"] = []string{"unreviewed"}
			case "privileged":
				container["Privileged"] = true
			case "approval":
				delete(changed, "Rules")
			case "image":
				container["Image"] = "minka:latest"
			case "rollback":
				if bundle.service {
					delete(p("Service"), "DeploymentConfiguration")
				} else {
					container["PortMappings"] = []any{8080}
				}
			}
			if reviewContract(changed, bundle.service) == nil {
				t.Fatal("accepted drift", bundle.label, mutation)
			}
		}
	}
}
