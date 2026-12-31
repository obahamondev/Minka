package awstarget

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	cw "github.com/aws/aws-sdk-go-v2/service/cloudwatch/types"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	"github.com/aws/aws-sdk-go-v2/service/ecs"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/release"
)

type syntheticProbe func(*http.Request) (*http.Response, error)

func (f syntheticProbe) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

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
	ack, exists, unavailable, different, missingBytes := false, false, false, false, false
	manifestReads := 0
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
			exists = true
			if ack {
				return resp("{}"), nil
			}
			return nil, domain.ErrUnknown
		case strings.HasSuffix(action, "DescribeImages"):
			if unavailable {
				return nil, domain.ErrUnknown
			}
			if !exists {
				x := resp(`{"__type":"ImageNotFoundException","message":"missing"}`)
				x.StatusCode = 400
				return x, nil
			}
			lookups++
			b, _ := json.Marshal(detail)
			return resp(fmt.Sprintf(`{"imageDetails":[%s]}`, b)), nil
		case strings.HasSuffix(action, "BatchGetImage"):
			manifestReads++
			var in struct {
				RegistryId, RepositoryName string
				ImageIds                   []struct{ ImageDigest, ImageTag string }
				AcceptedMediaTypes         []string
			}
			if json.NewDecoder(req.Body).Decode(&in) != nil || in.RegistryId != account || in.RepositoryName != "sample" || len(in.ImageIds) != 1 ||
				in.ImageIds[0].ImageDigest != digest || in.ImageIds[0].ImageTag != "" || len(in.AcceptedMediaTypes) != 1 || in.AcceptedMediaTypes[0] != ociManifest {
				t.Fatal("digest readback not pinned")
			}
			if missingBytes {
				return resp(`{"images":[],"failures":[{"failureCode":"ImageNotFound"}]}`), nil
			}
			raw := string(manifest)
			if different {
				raw += " "
			}
			return resp(fmt.Sprintf(`{"images":[{"imageId":{"imageDigest":%q},"imageManifest":%q,"imageManifestMediaType":%q,"repositoryName":"sample","registryId":%q}]}`, digest, raw, ociManifest, account)), nil
		default:
			t.Fatal("unexpected operation")
		}
		return nil, domain.ErrDenied
	}))
	registry := Registry{Client: client, Account: account, Repository: "sample", URI: uri, Operation: op, FinalSHA: sha, BuildProfile: digest,
		Required: []string{"check"}, Expected: a, Manifest: manifest}
	if _, err := registry.Publish(t.Context(), a, op); !errors.Is(err, domain.ErrDenied) || writes != 0 {
		t.Fatal("no release authority", err)
	}
	allowed, err := registry.PlanPublish(t.Context(), op)
	if err != nil || allowed == nil {
		t.Fatal("missing publish intent", err)
	}
	registry.Fence = testFence(*allowed)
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
	unavailable = true
	if _, err := registry.Publish(t.Context(), a, op); !errors.Is(err, domain.ErrUnknown) || writes != 0 {
		t.Fatal("read failure authorized a write", err)
	}
	unavailable = false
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
	if ref, err := registry.Publish(t.Context(), registry.Expected, op); err != nil || ref != registry.Expected.RegistryRef || writes != 1 || manifestReads != 2 {
		t.Fatal("replay wrote again", err)
	}
	different = true
	if _, err := registry.Publish(t.Context(), registry.Expected, op); !errors.Is(err, domain.ErrStale) || writes != 1 {
		t.Fatal("changed manifest accepted", err)
	}
	different = false
	missingBytes = true
	if _, err := registry.Publish(t.Context(), registry.Expected, op); !errors.Is(err, domain.ErrUnknown) || writes != 1 {
		t.Fatal("partial manifest lookup wrote again", err)
	}
	missingBytes = false
	detail["imageDigest"] = domain.Hash(nil)
	if _, err := registry.Publish(t.Context(), registry.Expected, op); !errors.Is(err, domain.ErrStale) || writes != 1 {
		t.Fatal("immutable tag collision caused a write", err)
	}
	// Separate first publish with a successful response and mismatching readback.
	ack, exists = true, false
	if _, err := registry.Publish(t.Context(), registry.Expected, op); !errors.Is(err, domain.ErrDenied) || writes != 1 {
		t.Fatal("tag no longer visible cannot authorize a retry", err)
	}
	// Independent synthetic first-write case, with a new operation tag.
	op = domain.Key("second-release")
	registry.Operation = op
	detail["imageTags"] = []string{"minka-" + op[7:]}
	registry.Fence = testFence(registry.intent())
	if ref, err := registry.Publish(t.Context(), registry.Expected, op); !errors.Is(err, domain.ErrUnknown) || ref != "" || writes != 2 {
		t.Fatal("a successful API response must not substitute for readback", err)
	}
	detail["imageDigest"] = digest
	if got, err := registry.Lookup(t.Context(), op); err != nil || got.Digest != digest || writes != 2 {
		t.Fatal("later readback issued another write", err)
	}
}

const taskResponse = `{"taskDefinition":{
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
		}]}}`

const primaryResponse = `{"services":[{"serviceArn":%q,"status":"ACTIVE","taskDefinition":%q,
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

const runningResponse = `{"tasks":[{"taskArn":%q,"clusterArn":"arn:aws:ecs:us-east-1:000000000000:cluster/test","group":"service:sample",
      "taskDefinitionArn":%q,"launchType":"FARGATE","platformVersion":"1.4.0","lastStatus":"RUNNING","desiredStatus":"RUNNING",
      "healthStatus":"HEALTHY","containers":[{"taskArn":%q,"name":"api","image":%q,"imageDigest":%q,"lastStatus":"RUNNING","healthStatus":"HEALTHY"}]}]}`

func TestECSRevision(t *testing.T) {
	dest := release.Destination{Account: "000000000000", Region: "us-east-1", Resource: "arn:aws:ecs:us-east-1:000000000000:service/test/sample", Slot: "test", Container: "api", ProbeURL: "https://example.invalid/check"}
	task := "arn:aws:ecs:us-east-1:000000000000:task-definition/demo:8"
	sha := "431dff1773ff8d991c3494966511c099733a6c0e"
	manifest := []byte(fmt.Sprintf(`{"schemaVersion":2,"mediaType":%q,"config":{"mediaType":%q,"size":350,"digest":%q},"layers":[{"mediaType":"application/vnd.oci.image.layer.v1.tar","size":131072,"digest":%q}]}`,
		ociManifest, ociConfig, domain.Key("service-config"), domain.Key("service-layer")))
	digest := domain.Hash(manifest)
	uri := dest.Account + ".dkr.ecr.us-east-1.amazonaws.com/minka-sample"
	a := release.Artifact{Type: "oci", Source: sha, BuildRun: "demo", Digest: digest, RegistryRef: uri + "@" + digest, BuildProfile: digest, Provenance: digest, SBOM: digest, Scan: "passed", Checks: []release.Check{{ID: "check", Source: sha, Status: "passed", At: 1, Proof: digest}}}
	p := release.Profile{CostMicros: new(int64), CapMicros: new(int64), ObservationSeconds: 60, EvidenceAgeSeconds: 120, Project: "sample", Version: "v1", Environment: "staging", Target: "ecs-fargate", Policy: digest, BuildProfile: digest, Required: []string{"check"}, Registry: uri, DestinationHash: domain.Key(dest)}
	plan, e := release.NewPlan(a, p, sha)
	if e != nil {
		t.Fatal(e)
	}
	v := release.Binding{Destination: dest, Plan: plan, Revision: task}
	current := strings.TrimSuffix(task, ":8") + ":7"
	sampleTask := fmt.Sprintf(taskResponse, task, a.RegistryRef)
	sampleService := primaryResponse
	describedTask, describedService := sampleTask, sampleService
	taskARN := ecsPrefix(dest) + "task/test/" + strings.Repeat("c", 32)
	listed := fmt.Sprintf(`{"taskArns":[%q]}`, taskARN)
	healthy := fmt.Sprintf(runningResponse, taskARN, task, taskARN, a.RegistryRef, digest)
	running := healthy
	oldTask, oldDigest := current, domain.Key("old")
	initial := strings.ReplaceAll(strings.ReplaceAll(healthy, task, oldTask), digest, oldDigest)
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
		case strings.HasSuffix(action, "ListTasks"):
			var request struct {
				Cluster, ServiceName, DesiredStatus string
				MaxResults                          int
			}
			if json.NewDecoder(req.Body).Decode(&request) != nil || request.Cluster != dest.Slot || request.ServiceName != "sample" || request.DesiredStatus != "RUNNING" || request.MaxResults != 2 {
				t.Fatal("unscoped task listing")
			}
			return resp(listed), nil
		case strings.HasSuffix(action, "DescribeTasks"):
			var request struct {
				Cluster string
				Tasks   []string
			}
			if json.NewDecoder(req.Body).Decode(&request) != nil || request.Cluster != dest.Slot || len(request.Tasks) != 1 || request.Tasks[0] != taskARN {
				t.Fatal("wrong task described")
			}
			if current == oldTask {
				return resp(initial), nil
			}
			return resp(running), nil
		case strings.HasSuffix(action, "DescribeServices"):
			return resp(fmt.Sprintf(describedService, dest.Resource, current, current)), nil
		}
		return nil, domain.ErrDenied
	}))
	publishKey := domain.Key("ecr-operation")
	published := true
	registryClient := ecr.NewFromConfig(config(func(req *http.Request) (*http.Response, error) {
		switch action := req.Header.Get("X-Amz-Target"); {
		case strings.HasSuffix(action, "DescribeRepositories"):
			return resp(fmt.Sprintf(`{"repositories":[{"registryId":"000000000000","repositoryName":"minka-sample","repositoryUri":%q,"imageTagMutability":"IMMUTABLE"}]}`, uri)), nil
		case strings.HasSuffix(action, "DescribeImages"):
			return resp(fmt.Sprintf(`{"imageDetails":[{"imageManifestMediaType":%q,"artifactMediaType":%q,"registryId":"000000000000","repositoryName":"minka-sample","imageDigest":%q,"imageStatus":"ACTIVE","imageTags":[%q]}]}`, ociManifest, ociConfig, digest, "minka-"+publishKey[7:])), nil
		case strings.HasSuffix(action, "BatchGetImage"):
			if !published {
				return resp(`{"failures":[{"failureCode":"ImageNotFound"}]}`), nil
			}
			return resp(fmt.Sprintf(`{"images":[{"imageId":{"imageDigest":%q},"imageManifest":%q,"imageManifestMediaType":%q,"repositoryName":"minka-sample","registryId":"000000000000"}]}`, digest, manifest, ociManifest)), nil
		default:
			t.Fatal("ECS cannot publish layers or manifests")
		}
		return nil, domain.ErrDenied
	}))
	registry := &Registry{Client: registryClient, Account: dest.Account, Repository: "minka-sample", URI: uri, Operation: publishKey, FinalSHA: sha,
		BuildProfile: digest, Required: p.Required, Expected: a, Manifest: manifest}
	driver := Targets{ECS: client, Account: dest.Account, Region: dest.Region, ServiceRegistry: registry}
	if err := driver.Apply(t.Context(), v, digest, false); !errors.Is(err, domain.ErrDenied) || writes != 0 {
		t.Fatal("missing guard", err)
	}
	describedService = `{"failures":[{"arn":%q,"reason":"MISSING"}],"services":[],"ignored":[%q,%q]}`
	if err := driver.Apply(t.Context(), v, digest, true); !errors.Is(err, ErrNoPredecessor) || writes != 0 {
		t.Fatal("first launch cannot roll back", err)
	}
	describedService = sampleService
	intent, err := driver.PlanService(t.Context(), v, digest, false)
	if err != nil || intent == nil || intent.PreviousDigest != oldDigest || intent.PreviousRevision != oldTask || writes != 0 {
		t.Fatal("invalid predecessor", err)
	}
	driver.Fence = testFence(*intent)
	published = false
	if err := driver.Apply(t.Context(), v, digest, false); !errors.Is(err, domain.ErrUnknown) || writes != 0 {
		t.Fatal("missing service readback", err)
	}
	published = true
	if err := driver.Apply(t.Context(), v, digest, true); err == nil || writes != 0 {
		t.Fatal("swap rollback")
	}
	for from, to := range map[string]string{
		"sg-00000000000000000":     "sg-22222222222222222",
		"subnet-11111111111111111": "subnet-22222222222222222",
		"targetgroup/minka-test":   "targetgroup/minka-other",
	} {
		// Even a consistent primary and service with valid IDs cannot
		// replace the network or target selected in the reviewed intent.
		describedService = strings.ReplaceAll(sampleService, from, to)
		if describedService == sampleService {
			t.Fatal("inactive test", from)
		}
		if err := driver.Apply(t.Context(), v, digest, false); !errors.Is(err, domain.ErrDenied) || writes != 0 {
			t.Fatal("network drift", err)
		}
	}
	describedService = sampleService
	describedTask = strings.ReplaceAll(sampleTask, "role/minka-review", "role/minka-other")
	if err := driver.Apply(t.Context(), v, digest, false); !errors.Is(err, domain.ErrDenied) || writes != 0 {
		t.Fatal("execution role drift", err)
	}
	describedTask = sampleTask
	original := initial
	initial = strings.ReplaceAll(initial, oldDigest, domain.Key("newer"))
	if err := driver.Apply(t.Context(), v, digest, false); !errors.Is(err, domain.ErrDenied) || writes != 0 {
		t.Fatal("predecessor drift", err)
	}
	initial = original
	if e = driver.Apply(t.Context(), v, digest, false); e != nil {
		t.Fatal(e)
	}
	if got, e := driver.Current(t.Context(), v); e != nil || got != task {
		t.Fatal(e)
	}
	if e = driver.Apply(t.Context(), v, digest, false); e != nil || writes != 1 {
		t.Fatal("duplicate update", e)
	}
	t.Run("verified staging needs fresh ECR, running task, smoke and monitor", func(t *testing.T) {
		// All transports below are local doubles. Only the SDK, monitor and
		// release protocol run here. There is no AWS identity or HTTP listener.
		probeDigest, smoke, changeAfterProbe, observed := digest, true, false, true
		probes := 0
		broker := release.Broker{
			Targets: map[string]release.Binding{v.Key(): v}, Driver: driver,
			Transport: syntheticProbe(func(r *http.Request) (*http.Response, error) {
				if r.Method != http.MethodGet || r.URL.String() != dest.ProbeURL || r.Header.Get("Cache-Control") != "no-store, no-cache" {
					t.Fatal("probe outside approved target")
				}
				probes++
				if changeAfterProbe {
					published = false
				}
				return resp(fmt.Sprintf(`{"Source":%q,"Digest":%q,"Ready":true,"Healthy":true,"Smoke":%t}`, sha, probeDigest, smoke)), nil
			}),
			Monitor: func(ctx context.Context, b release.Binding, r release.Receipt) (release.Observation, error) {
				now := time.Now().UTC()
				window := &series{}
				if observed {
					window.points = []cw.Datapoint{{Timestamp: aws.Time(now.Truncate(time.Minute).Add(-time.Minute)), Minimum: aws.Float64(1)}}
				}
				m := Health{Account: dest.Account, Region: dest.Region, Project: p.Project}
				return m.read(ctx, b, r, window, now)
			},
		}
		r, err := broker.Inspect(t.Context(), v.Key())
		if err != nil {
			t.Fatal(err)
		}
		// Model the earlier admission of a TEST task whose minute is now complete.
		r.At = time.Now().UTC().Truncate(time.Minute).Add(-time.Minute).Unix()
		if ev, err := broker.Verify(t.Context(), r); err != nil || !ev.Valid(plan) || probes != 1 {
			t.Fatal("complete synthetic chain refused", err)
		}
		published = false
		if _, err := broker.Inspect(t.Context(), v.Key()); err == nil {
			t.Fatal("matched running task accepted without ECR readback")
		}
		if err := driver.Apply(t.Context(), v, digest, false); err == nil || writes != 1 {
			t.Fatal("reconciliation skipped ECR or repeated a write", err)
		}
		published = true
		changeAfterProbe = true
		if _, err := broker.Verify(t.Context(), r); err == nil {
			t.Fatal("registry disappeared during independent probe")
		}
		changeAfterProbe = false
		published = true
		probeDigest = oldDigest
		if _, err := broker.Verify(t.Context(), r); err == nil {
			t.Fatal("another release passed its smoke result")
		}
		probeDigest = digest
		smoke = false
		if ev, err := broker.Verify(t.Context(), r); err != nil || ev.Valid(plan) {
			t.Fatal("expected a measured smoke failure", err)
		}
		smoke = true
		observed = false
		if _, err := broker.Verify(t.Context(), r); !errors.Is(err, domain.ErrWait) {
			t.Fatal("missing independent observation", err)
		}
		describedService = strings.ReplaceAll(sampleService, "sg-00000000000000000", "sg-22222222222222222")
		if _, err := broker.Inspect(t.Context(), v.Key()); !errors.Is(err, domain.ErrStale) {
			t.Fatal("changed service network counted as existing receipt", err)
		}
		describedService = sampleService
		if writes != 1 {
			t.Fatal("verification duplicated service update")
		}
	})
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
	for _, bad := range []string{
		strings.Replace(healthy, `"imageDigest":"`+digest, `"imageDigest":"`+domain.Key("other"), 1),
		strings.Replace(healthy, "service:sample", "service:other", 1),
		strings.Replace(healthy, task+"\"", "other\"", 1),
		strings.Replace(healthy, "HEALTHY", "UNKNOWN", 1),
		strings.ReplaceAll(healthy, "RUNNING", "STOPPED"),
		strings.Replace(healthy, "\"containers\":", "\"enableExecuteCommand\":true,\"containers\":", 1),
		strings.Replace(healthy, a.RegistryRef, uri+":latest", 1),
		strings.Replace(healthy, `"tasks":`, `"failures":[{"reason":"MISSING"}],"tasks":`, 1),
	} {
		running = bad
		if bad == healthy {
			t.Fatal("inactive running-task mutation")
		}
		if _, e := driver.Current(t.Context(), v); e == nil {
			t.Fatal("accepted a divergent running task")
		}
		if e := driver.Apply(t.Context(), v, digest, false); e == nil || writes != 1 {
			t.Fatal("rewrote during uncertain rollout", e)
		}
	}
	running = healthy
	for _, page := range []string{`{"taskArns":[]}`, fmt.Sprintf(`{"taskArns":[%q],"nextToken":"another-page"}`, taskARN), fmt.Sprintf(`{"taskArns":[%q,%q]}`, taskARN, taskARN), strings.Replace(listed, "/test/", "/other/", 1)} {
		listed = page
		if _, err := driver.Current(t.Context(), v); err == nil {
			t.Fatal("ambiguous task read")
		}
	}
	// An empty list alone does not prove that the recorded task stopped.
	stopped := strings.ReplaceAll(healthy, "RUNNING", "STOPPED")
	stopped = strings.Replace(stopped, `"taskArn":`, `"stoppedAt":1700000000,"taskArn":`, 1)
	describedService = strings.ReplaceAll(strings.ReplaceAll(sampleService, `"desiredCount":1`, `"desiredCount":0`), `"runningCount":1`, `"runningCount":0`)
	listed = `{"taskArns":[]}`
	running = healthy
	if _, e := driver.VerifyServiceStop(t.Context(), v, []string{taskARN}); !errors.Is(e, domain.ErrWait) {
		t.Fatal("running task counted as stopped", e)
	}
	running = stopped
	proof, e := driver.VerifyServiceStop(t.Context(), v, []string{taskARN})
	if e != nil || proof.Tasks != 1 || !domain.Digest(proof.Proof) || proof.Digest != digest || proof.State != "service_stopped" {
		t.Fatal("no stop receipt", e)
	}
	for _, bad := range [][]string{nil, {taskARN, taskARN}, {strings.Replace(taskARN, "test/", "other/", 1)}} {
		if _, e := driver.VerifyServiceStop(t.Context(), v, bad); !errors.Is(e, domain.ErrDenied) {
			t.Fatal("invalid task set")
		}
	}
	running = strings.ReplaceAll(stopped, digest, domain.Key("different"))
	if _, e := driver.VerifyServiceStop(t.Context(), v, []string{taskARN}); !errors.Is(e, domain.ErrStale) {
		t.Fatal("other image accepted")
	}
	running = stopped
	listed = `{"taskArns":[],"nextToken":"unknown"}`
	if _, e := driver.VerifyServiceStop(t.Context(), v, []string{taskARN}); !errors.Is(e, domain.ErrUnknown) {
		t.Fatal("incomplete stop accepted")
	}
	describedService = sampleService
	if _, e := driver.VerifyServiceStop(t.Context(), v, []string{taskARN}); !errors.Is(e, domain.ErrWait) || writes != 1 {
		t.Fatal("other tasks remain")
	}
	wrong := v
	wrong.Destination.Slot = "other"
	wrong.Plan.Profile.DestinationHash = domain.Key(wrong.Destination)
	wrong.Plan, e = release.NewPlan(a, wrong.Plan.Profile, sha)
	if e != nil || !wrong.Valid() || driver.allows(wrong) {
		t.Fatal("service ARN not bound to cluster", e)
	}
}
