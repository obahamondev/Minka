# Offline Fargate review

This Go module has three distinct outputs. The default app remains the existing encrypted evidence store. The CI-only synthesis produces two additional, deliberately inert templates. Both contain a failing CloudFormation rule. Neither is reachable from the default app. Use the GitHub Actions artifact named `review-plans-<controller commit>` and verify `sha256sum --check SHA256SUMS`. The workflow compares the original evidence template with a fixed Git baseline. It makes no account diff or change set.

| Template | Valid input | Evidence to inspect |
| --- | --- | --- |
| CHECK | One immutable Linux ARM64 QA image for a Git candidate. No listener. | The executable runs three bounded acceptance tests. The template contains only a task definition and execution role. The runner prerequisites in metadata are an explicit contract for a separate controller. |
| SERVICE | A **different** reviewed, long-running image, private target group and an existing healthy rollback revision. | A private service on port 8080, built-in health command, deployment circuit breaker with rollback, desired count one and rolling capacity up to two. The local loopback package and QA image are both ineligible. |

Both plans use Fargate Linux 1.4, 0.25 vCPU and 0.5 GiB. Digest-only ECR pull, log-stream permissions for the ticket, account-bound ECS trust, a non-root user, read-only root, dropped capabilities and no application IAM role. The token request is the only registry action with resource `*`. The task needs no secret. A future secret reference would require a new scope, narrow execution permissions and rotation review. No host mount, public IP, shell access, provisioning, registry write, image scan assertion or activation grant is implied.

Before any new implementation could obtain release approval, an operator would need to attest the destination account and region, private subnets across zones, routes, endpoint and security group policies, retained redacted logs, dedicated immutable repository, deployment roles and expected previous digest. Bind a current scan and SBOM to the actual manifest digest, reconcile ECR after publication by digest, review the exact account change set and cost ceiling, then obtain a separate release decision. A task reference alone cannot prove network containment. Reject tag drift, an unmeasured bill, unexpected privileges, conflicting changes, missing previous healthy service, and missing independent smoke. For a one-shot task the controller must stop it on timeout and verify termination. A service rollback requires a previous completed deployment and an independent health check on the restored digest.

A three-minute validation task at the [US East (N. Virginia) ARM sample rates](https://aws.amazon.com/fargate/pricing/) illustrates CPU and memory only. 180 × (0.25 × $0.0000089944 + 0.5 × $0.0000009889) = $0.000493749. Billing starts at image pull with a one-minute Linux minimum. Registry, retained data, networking, load balancing, logs, storage beyond the allowance, service overlap and taxes are excluded. No account quote, total or spend approval is available.

References include the [ECS execution role](https://docs.aws.amazon.com/AmazonECS/latest/developerguide/task_execution_IAM_role.html) and [deployment circuit breaker](https://docs.aws.amazon.com/AmazonECS/latest/developerguide/deployment-circuit-breaker.html).

## Inspect a ticket without AWS credentials

After local QA, choose **Delivery → AWS plan → Verify plans offline**. The operator replays the exact ticket version, checks the design and any local release decision against adjacent events, verifies the package and recreates the validation archive from its bounded in-memory layer. No code from an archive runs. The browser compares the exported JSON, both template checksums, bound inputs, missing fields and blockers with its current snapshot. A template mismatch or a stale snapshot stops export.

Choose **Review JSON** and download **Event log** at the same version. The `evidence_sha256` field of `aws-review.json` must equal the hash of the event log bytes. CI compares both `ci/plans` files with the canonical offline CDK output. This is a consistency check. Identity, effective permissions, live routes, scan freshness, an account-specific change set and release authority each require independent evidence. An archived scan can match the QA container while the protected release gate remains closed.

Both reviews bind Candidate, Design and Ticket. CHECK binds the immutable QA ManifestDigest. SERVICE binds a **different** ManifestDigest for the HTTP image and leaves TargetGroup unresolved. Each digest must later match the manifest returned by the designated immutable ECR repository byte for byte. A push that converts or recompresses layers requires a new review. Network, cluster, bootstrap and registry parameters remain unresolved for both. The planner has no account selector, SDK connection, task runner, publish operation or apply button. An interrupted check is read-only and safe to repeat.

## SERVICE review without an AWS account

1. In Delivery choose AWS plan, Verify plans offline, then Service. Save `service.oci.tar`, `aws-review.json`, `package.zip` and `evidence.json` at the same version. Check `service_image.archive` against the TAR bytes. Its single OCI manifest must match `service.bound.ManifestDigest`. Check the layer's only executable against `service_image.executable` and verify the fixed non-root entry point `/service`. Keep this archive offline.
2. Compare `src/main.go` and `service/service_linux_arm64.go` from the package. The exact HTTP handler survives. The separate adapter accepts port 8080 and provides `/service check`. The Mac launches only its loopback binary with inherited descriptors, never this ARM64 image.
3. Match the controller commit, job, attempt, candidate, test digest, adapter, executable and OCI identity before citing an archived result. In the review-branch job the service is rebuilt twice, scanned against the same vulnerability DB as CHECK and inventoried with CycloneDX. The job runs under Docker with networking disabled, no mounts or published ports, read-only root, no new privileges, all capabilities dropped, 1 CPU, 128 MiB and at most 48 processes. A separate static probe shares only this isolated network namespace to verify GET 200, POST 405 and an unknown path 404. The job requires a clean stop. Artifacts exclude executables, image layers and raw scanner output.
4. A production decision would require the real caller, region, network routes, scoped permissions, registry and current scan, health path, healthy predecessor digest, exact account change set and an approved total cost window. Include simultaneous tasks, ECR storage and scanning, load balancer, endpoints or NAT, logs, data transfer and taxes. Current authorized spend is USD 0. The all-in price and actual bill are unknown. No AWS action is available here.

## Private TEST handoff

The local controller can verify a plan without credentials. Use **AWS plan** on the ticket, select **Service**, verify both templates, then save **Plan and evidence · ZIP** and **Service OCI**. Copy the full review hash from the screen independently of the files. The current controller exports a single transaction. A changed ticket version requires a new handoff.

From the extracted Mac package, set `review` to the exact `sha256:…` value and use the two downloads.

```sh
./bin/minka aws plan -review "$review" \
  -service "$HOME/Downloads/Minka-service.oci.tar" \
  < "$HOME/Downloads/Minka-aws-review.zip"
```

Expect `offline_blocked`, `service_bytes_verified=true`, the Git SHA of the candidate and a **different** SHA for the controller. Omitting `-service` verifies metadata only and changes the plan hash. Use the emitted `plan_sha256` as `plan` below for the intentional refusal.

```sh
./bin/minka aws apply -review "$review" -plan "$plan" \
  -service "$HOME/Downloads/Minka-service.oci.tar" \
  < "$HOME/Downloads/Minka-aws-review.zip"
```

The local profile always exits 1 on apply. The exact plan produces a repeatable `denied` receipt with zero AWS requests. A wrong pin, stale binary, damaged archive, changed decision or substituted CHECK image fails before a receipt. Hashes establish consistency with the pinned snapshot. Provider signatures, human authority and resource existence require independent evidence.

## Separate operator path for a future AWS TEST

**Stop at the first missing dependency.** Nothing below grants permission. The local demo, the existing controller-image workflow and a successful CDK synth cannot request deployment. This checkout supplies no connected installation authority, watchdog or live service observation.

1. **Identify.** The owner renews only an existing dedicated TEST session with `aws login --profile "$MINKA_TEST_PROFILE"` when expired. Use `aws sts get-caller-identity --profile "$MINKA_TEST_PROFILE" --no-cli-pager` locally. Match the expected account, principal and region privately before any further reads. Share only a masked result. If no dedicated identity exists, stop. Never paste a token or a login URL into a ticket.
2. **Scope.** Select one isolated TEST account, region, cluster, service, repository, private target group, two approved subnets, one security group, execution role, log group and independent monitoring endpoint. Require evidence of private routes, egress restrictions, no public IP, no ECS Exec and an explicit retention owner. Read only named resources, never enumerate an account to guess the target. Keep the review tags for application, environment, purpose, ticket, Git candidate and design. Inventory and bind resources before changing anything.
3. **Qualify the service.** Match the reviewed manifest, test source, exact Git SHA, independent build and QA jobs and the protected builder's provenance. Check the Linux ARM64 **SERVICE** archive, config, layer, handler, adapter and executable. Require its own CycloneDX SBOM and a fresh policy-passing vulnerability and secret scan with tool and database identity. Reject a CHECK or controller digest, mutable tag, OCI index or converted image. Preserve evidence independently of the submitter.
4. **Quote and bound.** Review explicit total and ceiling in USD micros. Include registry storage and scanning, CPU, memory, private endpoints or NAT, load balancer, logs, retention, transfer, overlap, tax and cleanup. As an illustration only, using the embedded US East [Linux ARM example](https://aws.amazon.com/fargate/pricing/), two 0.25 vCPU / 0.5 GB tasks for 900 seconds yield `2 × 900 × (0.25 × 0.0000089944 + 0.5 × 0.0000009889) = USD 0.00493749` for compute alone. This is neither a quote nor a ceiling. The actual total is unknown. [AWS Budgets can lag](https://docs.aws.amazon.com/cost-management/latest/userguide/budgets-managing-costs.html). Require the independent deadline owner to enforce one desired task, peak two, no scaling or unattended replacement loop, and shutdown within the approved window of at most 15 minutes. The Go fence checks the watchdog commitment and time, it cannot run the watchdog from the laptop.
5. **Review infrastructure.** Accountless synthesis compares the two byte-exact templates and their security invariants. Keep `NoExecution` intact. A separately reviewed account-specific template, read-only diff against current state, effective IAM, reviewed roles and any necessary change-set operation need their own permissions and review. Capture every create, replace, delete, persistent storage and teardown effect. No bootstrap, resource creation or execution here.
6. **Decide.** Record a different human reviewer, candidate, ticket, design, TEST binding, artifact, exact diff, predecessor, risks, cost, cleanup, expiry and current evidence. The protected installation must authenticate and atomically consume each `WriteReview` using the active operation and lease. The approval window cannot exceed 900 seconds or outlive scan and quote. The checked-in controller has no authority callback. No local JSON file can authorize this.
7. **Publish and observe.** A trusted builder must separately be permitted to stage the layer blobs. The registry adapter requires typed absence and a one-use claim before its single PutImage attempt. It reads the immutable tag, active image and actual OCI manifest bytes via BatchGetImage. On ambiguous response, reconcile the original operation first. Do not mint another key to retry. The ECS intent re-reads ECR, validates a pre-registered ARM64 definition and the previous healthy task, and binds network, role and target group. A separate claim covers only that switch. A timeout returns to inspection. Recheck the primary COMPLETED revision and one RUNNING, HEALTHY container reporting the exact digest.
8. **Verify staging.** Use an independent probe on the allowed private network for GET 200, wrong method 405 and absent path 404 against the reviewed path. The trusted probe endpoint must bind the running source and digest to those results. A request to the application handler alone does not supply that proof. The release broker checks the current service, task definition, healthy running digest and ECR manifest again after the independent probe. A deleted image or a change to the reviewed network invalidates the observation, even on replay. Verify complete separate CloudWatch minute samples for this release before and after observation. An isolated SDK test, ECR tag, CDK output or local loopback smoke alone never proves staging.
9. **Recover.** [Native rollback needs a prior COMPLETED deployment](https://docs.aws.amazon.com/AmazonECS/latest/developerguide/deployment-failure-detection.html). Require a healthy prior digest, compatible schema and explicit recovery decision. Verify the restored digest, private probe and monitor again. A first launch without an established healthy predecessor is outside the existing-switch adapter. A failed first launch calls for authorized stop and cleanup. Never report it as rollback. `VerifyServiceStop` reads only the named TEST service and recorded task ARNs, checks zero desired/running/pending counts twice, no current tasks and final STOPPED states with matching IDs and digest. Missing or partial reads cannot prove a stop.
10. **Close.** The cleanup owner must separately prove removal or approved retention of the exact TEST service, target registrations, tasks, alarms, logs, images, endpoints, roles and other dedicated resources. Record residual charges and final billing checks. Do not delete shared resources. A stop receipt covers service and tasks only. An approval or observation gap is a blocked incident.

### Access boundaries to review

| Principal | Minimum operations for the selected path |
| --- | --- |
| Read-only discovery | STS identity first. Named ECR repository, images and manifest. Named ECS service, task definition and tasks. Effective routes, target health, role and approved budget evidence only when separately scoped. |
| Protected builder / ECR publisher | Separate GitHub OIDC role. Trust the specific repository and protected ref, audience `sts.amazonaws.com`. If using a GitHub environment subject, enforce the reviewed branch and human review in that environment. No untrusted PR checkout. Only reviewed repository upload actions and manifest readback. |
| ECS operator | Separate OIDC role. DescribeServices, DescribeTaskDefinition, ListTasks scoped to the cluster and service, DescribeTasks, read-only ECR verification and a single UpdateService on the exact ARN. No wildcard PassRole, execution shell, registration or IAM write. `ecs:Rollback` is an internal intent for a separately approved UpdateService, never an IAM action. |
| Execution role | ECR authorization token, pull from the reviewed repository, create streams and put events only for the ticket log prefix. No task role or injected secrets. |
| Monitor and cleanup | Independent health publisher. Read-only deployment observer with CloudWatch GetMetricStatistics. Separate, time-limited cleanup authority bound to the TEST inventory. No approvals by either workload. |

Validate actual permissions and OIDC trust against the installation before authorization. No access policy is installed by this document.

### Reproduce the isolated checks

```sh
(cd infra/cdk && go test -count=1 -run '^(TestEvidenceStack|TestOfflineRuntime)$' ./...)
(cd integrations/aws && go test -race -vet=all -count=1 ./...)
go test -race -vet=all -count=1 -run '^(TestLocalBrowserBoundary|TestRealLocalLifecycle|TestFargateReviewInputs)$' ./internal/localrun
```

The SDK tests use synthetic HTTP responses with anonymous credentials. They verify one-use admission, stale grant refusal, unknown-cost refusal, lost acknowledgement, manifest mismatch, drift, failed first release, ambiguous stop and readback. They cannot validate a live session, pricing, topology or service.
