package awstarget

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/ecr"
	"github.com/aws/aws-sdk-go-v2/service/ecs"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/release"
)

func TestECRLostAcknowledgement(t *testing.T) {
	account := "000000000000"
	uri := account + ".dkr.ecr.us-east-1.amazonaws.com/sample"
	manifest := []byte(fmt.Sprintf(`{"schemaVersion":2,"mediaType":%q,"config":{"mediaType":%q,"size":350,"digest":%q},"layers":[{"mediaType":"application/vnd.oci.image.layer.v1.tar","size":131072,"digest":%q}]}`,
		ociManifest, ociConfig, domain.Key("config"), domain.Key("layer")))
	digest := domain.Hash(manifest)
	op := domain.Key("op")
	sha := "431dff1773ff8d991c3494966511c099733a6c0e"
	a := release.Artifact{Type: "oci", Source: sha, BuildRun: "demo", Digest: digest, RegistryRef: uri + "@" + digest, BuildProfile: digest, Provenance: digest, SBOM: digest, Scan: "passed", Checks: []release.Check{{ID: "check", Source: sha, Status: "passed", At: 1, Proof: digest}}}
	writes, lookups := 0, 0
	repository := map[string]any{"registryId": account, "repositoryName": "sample", "repositoryUri": uri, "imageTagMutability": "IMMUTABLE"}
	detail := map[string]any{"imageManifestMediaType": ociManifest, "artifactMediaType": ociConfig, "registryId": account, "repositoryName": "sample", "imageDigest": digest, "imageStatus": "ACTIVE", "imageTags": []string{"minka-" + op[7:]}}
	ack := false
	client := ecr.NewFromConfig(config(func(req *http.Request) (*http.Response, error) {
		action := req.Header.Get("X-Amz-Target")
		switch {
		case strings.HasSuffix(action, "DescribeRepositories"):
			b, _ := json.Marshal(repository)
			return resp(fmt.Sprintf(`{"repositories":[%s]}`, b)), nil
		case strings.HasSuffix(action, "PutImage"):
			var image struct{ ImageDigest, ImageManifest, ImageManifestMediaType, ImageTag, RegistryId, RepositoryName string }
			if json.NewDecoder(req.Body).Decode(&image) != nil || image.ImageDigest != digest ||
				image.ImageManifest != string(manifest) || image.ImageManifestMediaType != ociManifest ||
				image.ImageTag != "minka-"+op[7:] || image.RegistryId != account || image.RepositoryName != "sample" {
				t.Fatal("unexpected registry write inputs")
			}
			writes++
			if ack {
				return resp("{}"), nil
			}
			return nil, domain.ErrUnknown
		case strings.HasSuffix(action, "DescribeImages"):
			lookups++
			b, _ := json.Marshal(detail)
			return resp(fmt.Sprintf(`{"imageDetails":[%s]}`, b)), nil
		default:
			t.Fatal("unexpected operation")
		}
		return nil, domain.ErrDenied
	}))
	registry := Registry{client, account, "sample", uri, op, sha, digest, []string{"check"}, a, manifest}
	for _, bad := range []string{
		`{"schemaVersion":2}`,
		strings.Replace(string(manifest), ociManifest, "application/vnd.oci.image.index.v1+json", 1),
		strings.Replace(string(manifest), ociConfig, "application/vnd.cyclonedx+json", 1),
		strings.Replace(string(manifest), `"size":131072`, `"size":0`, 1),
		strings.Replace(string(manifest), `"layers":`, `"urls":["https://example.invalid"],"layers":`, 1),
		strings.Replace(string(manifest), `"schemaVersion":2`, `"schemaVersion":2,"schemaVersion":2`, 1),
	} {
		invalid := registry
		invalid.Manifest = []byte(bad)
		invalid.Expected.Digest = domain.Hash(invalid.Manifest)
		invalid.Expected.RegistryRef = uri + "@" + invalid.Expected.Digest
		if _, err := invalid.Publish(t.Context(), invalid.Expected, op); !errors.Is(err, domain.ErrDenied) {
			t.Fatal("invalid image accepted", err)
		}
		if _, err := invalid.Lookup(t.Context(), op); !errors.Is(err, domain.ErrDenied) {
			t.Fatal("invalid image reconciled", err)
		}
	}
	if writes != 0 || lookups != 0 {
		t.Fatal("invalid descriptor sent to SDK")
	}
	if ref, e := registry.Publish(t.Context(), a, op); e != nil || ref != a.RegistryRef || writes != 1 || lookups != 1 {
		t.Fatal(e, writes, lookups)
	}
	for _, uri := range []string{
		account + ".dkr.ecr.us-east-2.amazonaws.com/sample",
		account + ".dkr.ecr.us-east-1.amazonaws.com.example.invalid/sample",
		account + ".dkr.ecr.us-east-1.amazonaws.com/other/sample",
	} {
		wrong := registry
		wrong.URI = uri
		wrong.Expected.RegistryRef = uri + "@" + digest
		if _, err := wrong.Publish(t.Context(), wrong.Expected, op); !errors.Is(err, domain.ErrDenied) || writes != 1 {
			t.Fatal("repository mismatch", err)
		}
	}
	repository["imageTagMutability"] = "MUTABLE"
	if _, err := registry.Publish(t.Context(), a, op); !errors.Is(err, domain.ErrDenied) || writes != 1 {
		t.Fatal("mutable repository", err)
	}
	repository["imageTagMutability"] = "IMMUTABLE"
	for field, bad := range map[string]any{"registryId": "111111111111", "repositoryName": "other", "imageDigest": domain.Hash(nil), "imageTags": []string{"another"}, "imageStatus": "ARCHIVED", "imageManifestMediaType": "application/vnd.oci.image.index.v1+json", "artifactMediaType": "application/vnd.cyclonedx+json"} {
		old := detail[field]
		detail[field] = bad
		if _, err := registry.Lookup(t.Context(), op); err == nil || writes != 1 {
			t.Fatal("unverified reconciliation", field)
		}
		detail[field] = old
	}
	a.RegistryRef = uri + ":latest"
	if _, e := registry.Publish(t.Context(), a, op); e == nil || writes != 1 {
		t.Fatal("mutable identity")
	}
	ack = true
	detail["imageDigest"] = domain.Hash(nil)
	if ref, err := registry.Publish(t.Context(), registry.Expected, op); !errors.Is(err, domain.ErrUnknown) || ref != "" || writes != 2 {
		t.Fatal("a successful API response must not substitute for readback", err)
	}
	detail["imageDigest"] = digest
	if got, err := registry.Lookup(t.Context(), op); err != nil || got.Digest != digest || writes != 2 {
		t.Fatal("later readback issued another write", err)
	}
}
func TestECSRevision(t *testing.T) {
	dest := release.Destination{Account: "000000000000", Region: "us-east-1", Resource: "arn:aws:ecs:us-east-1:000000000000:service/test/sample", Slot: "test", Container: "api", ProbeURL: "https://example.invalid/check"}
	task := "arn:aws:ecs:us-east-1:000000000000:task-definition/demo:8"
	sha := "431dff1773ff8d991c3494966511c099733a6c0e"
	digest := domain.Key("image")
	uri := dest.Account + ".dkr.ecr.us-east-1.amazonaws.com/minka-sample"
	a := release.Artifact{Type: "oci", Source: sha, BuildRun: "demo", Digest: digest, RegistryRef: uri + "@" + digest, BuildProfile: digest, Provenance: digest, SBOM: digest, Scan: "passed", Checks: []release.Check{{ID: "check", Source: sha, Status: "passed", At: 1, Proof: digest}}}
	p := release.Profile{CostMicros: new(int64), CapMicros: new(int64), ObservationSeconds: 60, EvidenceAgeSeconds: 120, Project: "sample", Version: "v1", Environment: "staging", Target: "ecs-fargate", Policy: digest, BuildProfile: digest, Required: []string{"check"}, Registry: uri, DestinationHash: domain.Key(dest)}
	plan, e := release.NewPlan(a, p, sha)
	if e != nil {
		t.Fatal(e)
	}
	v := release.Binding{Destination: dest, Plan: plan, Revision: task}
	current := strings.TrimSuffix(task, ":8") + ":7"
	sampleTask := fmt.Sprintf(`{"taskDefinition":{
		"taskDefinitionArn":%q,"status":"ACTIVE","requiresCompatibilities":["FARGATE"],
		"networkMode":"awsvpc","cpu":"256","memory":"512",
		"executionRoleArn":"arn:aws:iam::000000000000:role/minka-review",
		"runtimePlatform":{"cpuArchitecture":"ARM64","operatingSystemFamily":"LINUX"},
		"containerDefinitions":[{"name":"api","image":%q,"user":"65532:65532",
			"essential":true,"readonlyRootFilesystem":true,"privileged":false,
			"linuxParameters":{"capabilities":{"drop":["ALL"]}},
			"healthCheck":{"command":["CMD","/service","check"],"interval":15,"timeout":4,"retries":3,"startPeriod":15},
			"portMappings":[{"containerPort":8080,"protocol":"tcp"}],
			"logConfiguration":{"logDriver":"awslogs","options":{"awslogs-group":"/minka/review/service","awslogs-region":"us-east-1","awslogs-stream-prefix":"LAB-1","mode":"non-blocking","max-buffer-size":"4m"}}
		}]}}`, task, a.RegistryRef)
	sampleService := `{"services":[{"serviceArn":%q,"status":"ACTIVE","taskDefinition":%q,
		"clusterArn":"arn:aws:ecs:us-east-1:000000000000:cluster/test","desiredCount":1,"runningCount":1,
		"launchType":"FARGATE","platformVersion":"1.4.0","enableExecuteCommand":false,
		"networkConfiguration":{"awsvpcConfiguration":{"assignPublicIp":"DISABLED",
			"securityGroups":["sg-00000000000000000"],"subnets":["subnet-00000000000000000","subnet-11111111111111111"]}},
		"loadBalancers":[{"containerName":"api","containerPort":8080,"targetGroupArn":"arn:aws:elasticloadbalancing:us-east-1:000000000000:targetgroup/minka-test/0000000000000000"}],
		"schedulingStrategy":"REPLICA","propagateTags":"TASK_DEFINITION","healthCheckGracePeriodSeconds":45,
        "deploymentController":{"type":"ECS"},"deploymentConfiguration":{"minimumHealthyPercent":100,"maximumPercent":200,"strategy":"ROLLING","deploymentCircuitBreaker":{"enable":true,"rollback":true}},
		"deployments":[{"status":"PRIMARY","rolloutState":"COMPLETED","taskDefinition":%q,"desiredCount":1,"runningCount":1,
            "launchType":"FARGATE","platformVersion":"1.4.0","networkConfiguration":{"awsvpcConfiguration":{"assignPublicIp":"DISABLED",
            "securityGroups":["sg-00000000000000000"],"subnets":["subnet-11111111111111111","subnet-00000000000000000"]}}}]}]}`
	describedTask, describedService := sampleTask, sampleService
	writes := 0
	client := ecs.NewFromConfig(config(func(req *http.Request) (*http.Response, error) {
		action := req.Header.Get("X-Amz-Target")
		switch {
		case strings.HasSuffix(action, "DescribeTaskDefinition"):
			return resp(describedTask), nil
		case strings.HasSuffix(action, "UpdateService"):
			writes++
			var target struct{ Cluster, Service, TaskDefinition string }
			if json.NewDecoder(req.Body).Decode(&target) != nil || target.Cluster != dest.Slot || target.Service != dest.Resource || target.TaskDefinition != task {
				t.Fatal("wrong target")
			}
			current = task
			return resp("{}"), nil
		case strings.HasSuffix(action, "DescribeServices"):
			return resp(fmt.Sprintf(describedService, dest.Resource, current, current)), nil
		}
		return nil, domain.ErrDenied
	}))
	driver := Targets{ECS: client, Account: dest.Account, Region: dest.Region}
	if e = driver.Apply(t.Context(), v, digest, false); e != nil {
		t.Fatal(e)
	}
	if got, e := driver.Current(t.Context(), v); e != nil || got != task {
		t.Fatal(e)
	}
	if e = driver.Apply(t.Context(), v, digest, false); e != nil || writes != 1 {
		t.Fatal("duplicate update", e)
	}
	for before, after := range map[string]string{
		`"timeout":4`: `"timeout":30`, `"retries":3`: `"retries":1`,
		`"interval":15`: `"interval":60`, `"startPeriod":15`: `"startPeriod":120`,
		`"containerPort":8080`: `"hostPort":9000,"containerPort":8080`,
		`"user":`:              `"credentialSpecs":["extra"],"user":`,
		`"linuxParameters":{`:  `"linuxParameters":{"devices":[{"hostPath":"extra"}],`,
		`"portMappings":`:      `"versionConsistency":"disabled","portMappings":`,
		`"name":"api"`:         `"name":"api","extraHosts":[{"hostname":"example.invalid","ipAddress":"127.0.0.1"}]`,
		a.RegistryRef:          uri + ":latest", "65532:65532": "0", "ARM64": "X86_64",
		`"readonlyRootFilesystem":true`: `"readonlyRootFilesystem":false`,
		`"privileged":false`:            `"privileged":true`,
		`"containerDefinitions":[`:      `"containerDefinitions":[{"name":"extra"},`,
		`"essential":true`:              `"essential":true,"environment":[{"name":"unreviewed","value":"extra"}]`,
		`"ALL"`:                         `"CHOWN"`, "/service": "other", `"networkMode"`: `"taskRoleArn":"unreviewed","networkMode"`,
	} {
		describedTask = strings.Replace(sampleTask, before, after, 1)
		if describedTask == sampleTask {
			t.Fatal("task mutation inactive", before)
		}
		if e = driver.Apply(t.Context(), v, digest, false); !errors.Is(e, domain.ErrStale) || writes != 1 {
			t.Fatal("task drift", before, e)
		}
	}
	describedTask = sampleTask
	for before, after := range map[string]string{
		`"healthCheckGracePeriodSeconds":45`: `"healthCheckGracePeriodSeconds":240`,
		`"minimumHealthyPercent":100`:        `"minimumHealthyPercent":0`, `"maximumPercent":200`: `"maximumPercent":500`,
		"ROLLING": "BLUE_GREEN", "TASK_DEFINITION": "NONE", "REPLICA": "DAEMON",
		"sg-00000000000000000": "sg-11111111111111111", "subnet-00000000000000000": "subnet-22222222222222222",
		`"status":"PRIMARY"`: `"status":"PRIMARY","failedTasks":1`, `"platformVersion":"1.4.0"`: `"platformVersion":"LATEST"`,
		`"rolloutState":`: `"serviceConnectConfiguration":{"enabled":true},"rolloutState":`,
		"cluster/test":    "cluster/different", "DISABLED": "ENABLED", "COMPLETED": "IN_PROGRESS", "PRIMARY": "ACTIVE",
		`"enableExecuteCommand":false`: `"enableExecuteCommand":true`, `"rollback":true`: `"rollback":false`,
		`"services"`: `"failures":[{"reason":"MISSING"}],"services"`,
	} {
		describedService = strings.Replace(sampleService, before, after, 1)
		if describedService == sampleService {
			t.Fatal("service mutation inactive", before)
		}
		if e = driver.Apply(t.Context(), v, digest, false); !errors.Is(e, domain.ErrUnknown) || writes != 1 {
			t.Fatal("service drift", before, e)
		}
	}
	describedService = sampleService
	wrong := v
	wrong.Destination.Slot = "other"
	wrong.Plan.Profile.DestinationHash = domain.Key(wrong.Destination)
	wrong.Plan, e = release.NewPlan(a, wrong.Plan.Profile, sha)
	if e != nil || !wrong.Valid() || driver.allows(wrong) {
		t.Fatal("service ARN not bound to cluster", e)
	}
}
