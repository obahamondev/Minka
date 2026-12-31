// Command minka-first-use-review cross-checks the only reviewed, deliberately
// inert first-use templates and the independently qualified SERVICE bytes.
// It has no live mode. Exit 3 means structurally matched and ineligible.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"

	awstarget "github.com/obahamondev/Minka/integrations/aws"
	"github.com/obahamondev/Minka/internal/domain"
)

var pinned = []struct {
	Name, SHA string
	Resources int
}{
	{"Guard", "33960eec34e16eb253c43cd565f6381c6bb7585a88f4e5f26266927944009382", 10},
	{"Registry", "655a4cc3df5764b6b2af172d13acca8efe24735822f658dc873130c9d7c3a47a", 2},
	{"Network", "8da9d7bb9328bcd00bd09d832f180d985732ff1eb7bcc232c14cae569f8b1421", 25},
	{"Service", "3850b3a83ff0e72279d17b6888be13f581467788d6264f4d3f15ff56d642ecbd", 7},
}

func read(root *os.Root, name string, max int64) ([]byte, error) {
	st, e := root.Lstat(name)
	if e != nil || !st.Mode().IsRegular() || st.Size() < 1 || st.Size() > max {
		return nil, domain.ErrInvalid
	}
	file, e := root.Open(name)
	if e != nil {
		return nil, domain.ErrInvalid
	}
	defer file.Close()
	now, e := file.Stat()
	if e != nil || !os.SameFile(st, now) || !now.Mode().IsRegular() {
		return nil, domain.ErrInvalid
	}
	raw, e := io.ReadAll(io.LimitReader(file, max+1))
	if e != nil || int64(len(raw)) != st.Size() {
		return nil, domain.ErrCorrupt
	}
	return raw, nil
}
func examine(dir string) (map[string]any, error) {
	root, e := os.OpenRoot(dir)
	if e != nil {
		return nil, domain.ErrInvalid
	}
	defer root.Close()
	proof, e := read(root, "proof.json", 2<<20)
	if e != nil {
		return nil, e
	}
	archive, e := read(root, "service.tar", 48<<20)
	if e != nil {
		return nil, e
	}
	lab, e := awstarget.CompareLab(archive, proof)
	if e != nil {
		return nil, e
	}
	hashes := map[string]string{}
	legacy := map[string]string{}
	roles := map[string]string{"Guard/CleanupRole": "cleanup", "Registry/Publisher": "publish", "Service/Observer": "observe"}
	count := 0
	for _, spec := range pinned {
		name := "MinkaTest" + spec.Name
		raw, e := read(root, name+".template.json", 2<<20)
		if e != nil || domain.Hash(raw) != "sha256:"+spec.SHA {
			return nil, domain.ErrCorrupt
		}
		var t struct {
			Metadata struct {
				MinkaStaticBinding struct {
					Candidate, Region, Service, Scope string
					ReleaseAllowed                    *bool
				}
			}
			Rules struct {
				NoExecution struct {
					Assertions []struct{ Assert map[string][]string }
				}
			}
			Resources map[string]struct {
				Type       string
				Properties json.RawMessage
			}
		}
		if json.Unmarshal(raw, &t) != nil || len(t.Resources) != spec.Resources {
			return nil, domain.ErrInvalid
		}
		b := t.Metadata.MinkaStaticBinding
		if b.Candidate != lab.Service.Candidate || b.Region != "us-east-1" || b.Service != lab.Service.Manifest || b.Scope != "FIRST_USE_ONLY" || b.ReleaseAllowed == nil || *b.ReleaseAllowed {
			return nil, domain.ErrDenied
		}
		q := t.Rules.NoExecution.Assertions
		if len(q) != 1 {
			return nil, domain.ErrDenied
		}
		v := q[0].Assert["Fn::Equals"]
		if len(v) != 2 || v[0] != "preview" || v[1] != "authorized" {
			return nil, domain.ErrDenied
		}
		schedules := 0
		for logical, r := range t.Resources {
			var f struct {
				State, ImageTagMutability, RepositoryName string
				EmptyOnDelete                             *bool
				DesiredCount                              *int
				DeploymentConfiguration                   struct {
					DeploymentCircuitBreaker struct{ Enable, Rollback *bool }
				}
			}
			switch r.Type {
			case "AWS::IAM::Role":
				if env, ok := roles[spec.Name+"/"+logical]; ok {
					expected, err := awstarget.RequiredTrialSubject(env)
					if err != nil || inspectTrust(r.Properties, env, expected) != "legacy_name_only" {
						return nil, domain.ErrDenied
					}
					legacy[logical] = expected
				}

			case "AWS::Scheduler::Schedule":
				if json.Unmarshal(r.Properties, &f) != nil || f.State != "DISABLED" {
					return nil, domain.ErrDenied
				}
				schedules++
			case "AWS::ECR::Repository":
				if json.Unmarshal(r.Properties, &f) != nil || f.RepositoryName != "minka-test-service" || f.ImageTagMutability != "IMMUTABLE" || f.EmptyOnDelete == nil || *f.EmptyOnDelete || !bytes.Contains(r.Properties, []byte("MinkaTestGuard-${RunKey}-StopVersion")) {
					return nil, domain.ErrDenied
				}
			case "AWS::ECS::Service":
				if json.Unmarshal(r.Properties, &f) != nil || f.DesiredCount == nil || *f.DesiredCount != 0 {
					return nil, domain.ErrDenied
				}
				c := f.DeploymentConfiguration.DeploymentCircuitBreaker
				if c.Enable == nil || !*c.Enable || c.Rollback == nil || *c.Rollback {
					return nil, domain.ErrDenied
				}
			}
		}
		if spec.Name == "Guard" && schedules != 2 {
			return nil, domain.ErrDenied
		}
		count += len(t.Resources)
		hashes[name] = domain.Hash(raw)
	}
	if len(legacy) != len(roles) {
		return nil, domain.ErrDenied
	}
	common := []string{}
	for _, reason := range lab.Blockers {
		if reason != "no_healthy_predecessor" {
			common = append(common, reason)
		}
	}
	return map[string]any{"scope": "offline_read_only", "outcome": "BLOCKED", "source": lab.Service.Candidate, "archive": lab.Service.Archive, "manifest": lab.Service.Manifest, "qualified_job": lab.Job,
		"templates": hashes, "planned_resources": count, "no_execution": true, "guard_armed": false, "initial_desired_count": 0,
		"registry_guard_required": true, "first_failure": "stop_and_verify_cleanup", "rollback_available": false,
		"incompatible_name_only_trusts_require": legacy,
		"update_only_blockers":                  []string{"no_healthy_predecessor"},
		"ecr_only_additional_blockers":          []string{"digest_cleanup_watchdog_not_attested"},
		"initial_deploy_additional_blockers":    []string{"isolated_probe_and_start_budget_not_attested"},
		"blockers":                              append(common, "legacy_oidc_subjects", "customization_policy_unverified", "historical_lab_bytes_not_publishable", "guard_disabled", "operator_identity_and_iam_unverified", "independent_cost_and_cleanup_not_armed"),
		"aws_calls":                             0, "authorized_usd": 0, "deployed": false, "cloud_authorized": false}, nil
}
func run(args []string, w io.Writer) int {
	if len(args) != 1 {
		return 2
	}
	r, e := examine(args[0])
	if e != nil {
		return 2
	}
	out := json.NewEncoder(w)
	out.SetIndent("", "  ")
	if out.Encode(r) != nil {
		return 2
	}
	return 3
}
func main() {
	code := run(os.Args[1:], os.Stdout)
	if code == 2 {
		fmt.Fprintln(os.Stderr, "Expected one directory with the exact four locked templates, service.tar and proof.json. Review denied.")
	}
	os.Exit(code)
}

// Audit already-sealed trust documents as data only. Never modify IAM,
// generate a trust policy, or imply the live OIDC settings were inspected.
func inspectTrust(raw []byte, env, expected string) string {
	var c struct {
		AssumeRolePolicyDocument struct {
			Statement []struct {
				Effect    string
				Condition struct{ StringEquals map[string]string }
			}
		}
	}
	if json.Unmarshal(raw, &c) != nil || len(c.AssumeRolePolicyDocument.Statement) != 1 {
		return "denied"
	}
	a := c.AssumeRolePolicyDocument.Statement[0]
	attrs := a.Condition.StringEquals
	if a.Effect != "Allow" || len(attrs) != 2 || attrs["token.actions.githubusercontent.com:aud"] != "sts.amazonaws.com" {
		return "denied"
	}
	val := attrs["token.actions.githubusercontent.com:sub"]
	if val == expected && expected != "" {
		return "matched"
	}
	if val == "repo:obahamondev/Minka:environment:minka-test-"+env {
		return "legacy_name_only"
	}
	return "denied"
}
