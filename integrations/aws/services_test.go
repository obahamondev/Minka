package awstarget

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/release"
	"io"
	"net/http"
	"strings"
	"testing"
)

type localHTTP func(*http.Request) (*http.Response, error)

func (f localHTTP) Do(r *http.Request) (*http.Response, error) { return f(r) }
func resp(raw string) *http.Response {
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(raw))}
}
func config(f localHTTP) aws.Config {
	return aws.Config{Region: "us-east-1", Credentials: aws.AnonymousCredentials{}, RetryMaxAttempts: 1, HTTPClient: f}
}
func TestS3Conditional(t *testing.T) {
	ctx := t.Context()
	data := "artifact"
	writes := 0
	client := s3.NewFromConfig(config(func(r *http.Request) (*http.Response, error) {
		if r.Method == "PUT" {
			writes++
			if r.Header.Get("If-None-Match") != "*" || r.Header.Get("X-Amz-Expected-Bucket-Owner") != "000000000000" {
				t.Fatal("missing write condition")
			}
			return resp(""), nil
		}
		return resp(data), nil
	}))
	bucket := Bucket{client, "demo-bucket", "000000000000", "test"}
	digest, e := bucket.Put(ctx, []byte(data))
	if e != nil || writes != 1 {
		t.Fatal(e)
	}
	if _, e = bucket.Get(ctx, digest); e != nil {
		t.Fatal(e)
	}
	data = "tampered"
	if _, e = bucket.Get(ctx, digest); e == nil {
		t.Fatal("digest mismatch")
	}
}
func TestLambdaVersion(t *testing.T) {
	ctx := t.Context()
	bytes := []byte("immutable")
	sum := sha256.Sum256(bytes)
	alias := "1"
	calls := 0
	client := lambda.NewFromConfig(config(func(r *http.Request) (*http.Response, error) {
		if strings.Contains(r.URL.Path, "aliases/") {
			if r.Method == "PUT" {
				body, _ := io.ReadAll(r.Body)
				if !strings.Contains(string(body), `"RevisionId":"a1"`) {
					t.Fatal("unguarded change")
				}
				calls++
				alias = "2"
			}
			return resp(fmt.Sprintf(`{"RevisionId":"a1","FunctionVersion":%q}`, alias)), nil
		}
		if r.URL.Query().Get("Qualifier") != "2" {
			t.Fatal("unversioned code")
		}
		return resp(fmt.Sprintf(`{"Configuration":{"CodeSha256":%q,"Version":"2"}}`, base64.StdEncoding.EncodeToString(sum[:]))), nil
	}))
	d := release.Destination{Account: "000000000000", Region: "us-east-1", Resource: "arn:aws:lambda:us-east-1:000000000000:function:sample", Slot: "staging", ProbeURL: "https://sample.invalid/health"}
	sha := "431dff1773ff8d991c3494966511c099733a6c0e"
	hash := domain.Hash(bytes)
	p := release.Profile{CostMicros: new(int64), CapMicros: new(int64), ObservationSeconds: 60, EvidenceAgeSeconds: 120, Project: "sample", Version: "v1", Environment: "staging", Target: "lambda", Policy: hash, BuildProfile: hash, Required: []string{"ci"}, Registry: "local", DestinationHash: domain.Key(d)}
	a := release.Artifact{Type: "lambda_zip", Digest: hash, BuildProfile: hash, BuildRun: "fixture", Provenance: hash, Source: sha, RegistryRef: "local@" + hash, Scan: "not_applicable", Checks: []release.Check{{ID: "ci", Source: sha, Proof: hash, Status: "passed", At: 1}}}
	plan, e := release.NewPlan(a, p, sha)
	if e != nil {
		t.Fatal(e)
	}
	v := release.Binding{Destination: d, Plan: plan, Revision: "2"}
	driver := Targets{Lambda: client, Account: d.Account, Region: d.Region}
	if e = driver.Apply(ctx, v, domain.Key("test"), false); e != nil {
		t.Fatal(e)
	}
	if x, e := driver.Current(ctx, v); e != nil || x != "2" || calls != 1 {
		t.Fatal(e, x)
	}
	v.Revision = "$LATEST"
	if e = driver.Check(ctx, v); e == nil {
		t.Fatal("mutable version")
	}
}
func TestNoImplicitCredentials(t *testing.T) {
	if _, e := Identity("us-east-1", "", nil); e == nil {
		t.Fatal("implicit credentials")
	}
	if _, e := (Vault{}).Resolve(context.Background(), "demo", "read"); e == nil {
		t.Fatal("implicit secret")
	}
}
