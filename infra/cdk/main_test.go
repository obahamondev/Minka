package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/aws/aws-cdk-go/awscdk/v2"
	"github.com/aws/jsii-runtime-go"
)

// Exercise the same Go constructs and real JSII synthesis used by the app.
// No CDK bootstrap, AWS account, asset publishing or deployment is involved.
func TestEvidenceStack(t *testing.T) {
	defer jsii.Close()
	dir := t.TempDir()
	app := awscdk.NewApp(&awscdk.AppProps{Outdir: jsii.String(dir), AutoSynth: jsii.Bool(false), AnalyticsReporting: jsii.Bool(false)})
	define(app)
	app.Synth(nil)
	data, e := os.ReadFile(filepath.Join(dir, "MinkaEvidence.template.json"))
	if e != nil {
		t.Fatal(e)
	}
	type resource struct {
		Type, DeletionPolicy, UpdateReplacePolicy string
		Properties                                struct {
			ImageTagMutability         string
			ImageScanningConfiguration struct{ ScanOnPush bool }
			EncryptionConfiguration    struct{ EncryptionType string }
			BucketEncryption           struct {
				ServerSideEncryptionConfiguration []struct{ ServerSideEncryptionByDefault struct{ SSEAlgorithm string } }
			}
			PublicAccessBlockConfiguration struct{ BlockPublicAcls, BlockPublicPolicy, IgnorePublicAcls, RestrictPublicBuckets bool }
			VersioningConfiguration        struct{ Status string }
			PolicyDocument                 struct {
				Statement []struct {
					Effect    string
					Condition struct{ Bool map[string]any }
				}
			}
		}
	}
	var tpl struct{ Resources map[string]resource }
	if e = json.Unmarshal(data, &tpl); e != nil {
		t.Fatal(e)
	}
	counts := map[string]int{}
	for _, r := range tpl.Resources {
		counts[r.Type]++
		p := r.Properties
		switch r.Type {
		case "AWS::ECR::Repository":
			if p.ImageTagMutability != "IMMUTABLE" || !p.ImageScanningConfiguration.ScanOnPush || p.EncryptionConfiguration.EncryptionType != "AES256" {
				t.Fatalf("ECR settings: tags=%q scan=%t encryption=%q", p.ImageTagMutability, p.ImageScanningConfiguration.ScanOnPush, p.EncryptionConfiguration.EncryptionType)
			}
		case "AWS::S3::Bucket":
			a := p.PublicAccessBlockConfiguration
			enc := p.BucketEncryption.ServerSideEncryptionConfiguration
			if !a.BlockPublicAcls || !a.BlockPublicPolicy || !a.IgnorePublicAcls || !a.RestrictPublicBuckets || p.VersioningConfiguration.Status != "Enabled" || len(enc) != 1 || enc[0].ServerSideEncryptionByDefault.SSEAlgorithm != "AES256" {
				t.Fatal("S3 security drift")
			}
		case "AWS::S3::BucketPolicy":
			secure := false
			for _, stmt := range p.PolicyDocument.Statement {
				if v, ok := stmt.Condition.Bool["aws:SecureTransport"]; ok && stmt.Effect == "Deny" && (v == "false" || v == false) {
					secure = true
				}
			}
			if !secure {
				t.Fatal("missing HTTPS policy")
			}
			continue
		default:
			t.Fatalf("unexpected resource %s", r.Type)
		}
		if r.DeletionPolicy != "Retain" || r.UpdateReplacePolicy != "Retain" {
			t.Fatal("resource not retained", r.Type)
		}
	}
	for _, kind := range []string{"AWS::ECR::Repository", "AWS::S3::Bucket", "AWS::S3::BucketPolicy"} {
		if counts[kind] != 1 {
			t.Fatal("unexpected count", kind, counts[kind])
		}
	}
	var manifest struct {
		Artifacts map[string]struct {
			Properties struct{ TerminationProtection bool }
		}
	}
	b, e := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if e != nil || json.Unmarshal(b, &manifest) != nil || !manifest.Artifacts["MinkaEvidence"].Properties.TerminationProtection {
		t.Fatal("stack termination protection is required", e)
	}
}
