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
	manifest := []byte(`{"schemaVersion":2}`)
	digest := domain.Hash(manifest)
	op := domain.Key("op")
	sha := "431dff1773ff8d991c3494966511c099733a6c0e"
	a := release.Artifact{Type: "oci", Source: sha, BuildRun: "demo", Digest: digest, RegistryRef: uri + "@" + digest, BuildProfile: digest, Provenance: digest, SBOM: digest, Scan: "passed", Checks: []release.Check{{ID: "check", Source: sha, Status: "passed", At: 1, Proof: digest}}}
	writes, lookups := 0, 0
	repository := map[string]any{"registryId": account, "repositoryName": "sample", "repositoryUri": uri, "imageTagMutability": "IMMUTABLE"}
	detail := map[string]any{"registryId": account, "repositoryName": "sample", "imageDigest": digest, "imageStatus": "ACTIVE", "imageTags": []string{"minka-" + op[7:]}}
	ack := false
	client := ecr.NewFromConfig(config(func(req *http.Request) (*http.Response, error) {
		action := req.Header.Get("X-Amz-Target")
		switch {
		case strings.HasSuffix(action, "DescribeRepositories"):
			b, _ := json.Marshal(repository)
			return resp(fmt.Sprintf(`{"repositories":[%s]}`, b)), nil
		case strings.HasSuffix(action, "PutImage"):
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
	for field, bad := range map[string]any{"registryId": "111111111111", "repositoryName": "other", "imageDigest": domain.Hash(nil), "imageTags": []string{"another"}, "imageStatus": "ARCHIVED"} {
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
	a := release.Artifact{Type: "oci", Source: sha, BuildRun: "demo", Digest: digest, RegistryRef: "sample@" + digest, BuildProfile: digest, Provenance: digest, SBOM: digest, Scan: "passed", Checks: []release.Check{{ID: "check", Source: sha, Status: "passed", At: 1, Proof: digest}}}
	p := release.Profile{CostMicros: new(int64), CapMicros: new(int64), ObservationSeconds: 60, EvidenceAgeSeconds: 120, Project: "sample", Version: "v1", Environment: "staging", Target: "ecs-fargate", Policy: digest, BuildProfile: digest, Required: []string{"check"}, Registry: "sample", DestinationHash: domain.Key(dest)}
	plan, e := release.NewPlan(a, p, sha)
	if e != nil {
		t.Fatal(e)
	}
	v := release.Binding{Destination: dest, Plan: plan, Revision: task}
	image := a.RegistryRef
	writes := 0
	client := ecs.NewFromConfig(config(func(req *http.Request) (*http.Response, error) {
		action := req.Header.Get("X-Amz-Target")
		switch {
		case strings.HasSuffix(action, "DescribeTaskDefinition"):
			return resp(fmt.Sprintf(`{"taskDefinition":{"taskDefinitionArn":%q,"containerDefinitions":[{"name":"api","image":%q}]}}`, task, image)), nil
		case strings.HasSuffix(action, "UpdateService"):
			writes++
			return resp("{}"), nil
		case strings.HasSuffix(action, "DescribeServices"):
			return resp(fmt.Sprintf(`{"services":[{"serviceArn":%q,"status":"ACTIVE","taskDefinition":%q,"desiredCount":1,"runningCount":1,"pendingCount":0,"deployments":[{}]}]}`, dest.Resource, task)), nil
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
	image = "sample:latest"
	if e = driver.Apply(t.Context(), v, digest, false); e == nil || writes != 1 {
		t.Fatal("mutable task image")
	}
}
