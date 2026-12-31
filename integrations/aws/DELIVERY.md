# TEST delivery review

**Cloud delivery is disabled.** This Go module adds a read-only inspector, a guarded ECR publisher and an ECS service update path. The Mac app, ticket engine and hosted workflows have no connection to those writes. The [desktop planner](../../infra/cdk/REVIEW.md) remains offline. Its templates retain their failing CloudFormation rules.

For an empty TEST target, see [First use and cleanup](FIRST_USE.md). The cold path has a separate journal and cannot activate a runner or reuse the update permit.

Start with the [ticket and release receipt walkthrough](../../docs/delivery-rehearsal.md) to carry the exact SERVICE from the controller into the test transport. The CLI and inspector can read evidence only. Neither transfers the local decision into a cloud permit.

## Reproduce without an account

Work in `integrations/aws` with Go 1.26.12, CGO, SQLite build prerequisites and the project's pinned module cache. The test transport implements the AWS wire protocols in memory with anonymous clients. The service binary in the provider tests is a parser fixture and never runs. Temporary databases use SQLite WAL.

```sh
export GOPROXY=off GOTOOLCHAIN=local GOWORK=off GOFLAGS=-mod=readonly
go test -race -vet=all -count=1 -v -run 'Test(ProtectedServicePath|RestorationNeedsObservedFailure|LostResponseLeavesPreviousUnconfirmed)$' .
```

The two `MINKA_TEST_ONLY` lines contain separate simulated decisions, journal proofs and observed digests. The third case deliberately withholds a success receipt. Fresh ephemeral test keys, nonces and timestamps change the hashes on each run. No test key is installed.

For the two historical checks, point `MINKA_QUALIFIED_OCI` and `MINKA_QUALIFIED_PROOF` at the original private LAB-1 r2 SERVICE archive and qualification receipt. Without those inputs only the historical tests skip. These inputs are never sent to a registry.

```sh
go run ./cmd/minka-inspect-service "$MINKA_QUALIFIED_OCI" "$MINKA_QUALIFIED_PROOF"
go test -count=1 -race -vet=all -timeout 90s -v ./...
go vet ./...
```

The inspector has no release flag. It checks regular files, canonical tar headers, the OCI graph, Linux ARM64, entry point, non-root identity, executable, candidate, tests and response hashes against [the qualification job](https://github.com/obahamondev/Minka/actions/runs/52990685487/job/164072234206). The historical scan measured LAB-1 r2. Its ticket has expired and only a normalized inventory was retained. The publisher rejects that archive and manifest. The app's LAB-1 r1, CHECK validation image, local executable and controller have different identities.

## Trust and order of operations

| Step | What the module enforces | What the installation must establish |
| --- | --- | --- |
| Candidate | One SERVICE archive and manifest, distinct successful build and QA checks at the same source SHA, original CycloneDX inventory, scanner pins, matching configuration and package, two matching feed hashes, current DB metadata and raw findings. High, critical, unknown or secret findings deny. Low and medium counts are included for review. | Protected builder and QA provenance, pinned Trivy commands and binary, independently corroborated DB files, authenticated scan output and custody of the original reports. |
| Decision | `ReviewTargets` checks the proposed operation and returns two domain-separated digests. There is no signing helper in the command. The broker verifies distinct Ed25519 signatures and checks the live lease, ticket version, revocation, quote, spend hold and watchdog at each write. | Independent human reviewer and attestation authority. Pin their public keys and verify effective permissions outside a ticket. Persist an exclusive, monotonically fenced lease and a budget reservation. A digest alone grants nothing. |
| Publication | `ServicePublication.Publish` checks the SDK principal with STS, exact immutable repository and typed tag absence. It conditionally sends the original config and layer, then puts the unmodified manifest. Read back the active image and exact bytes by digest. | A private ECR repository named `minka-test-service` in the approved account in `us-east-1`. Check registry replication, signing, scan rules, automation and retention immediately before review. |
| Service update | `StagingUpdate.Plan` requires an existing completed and healthy predecessor, task envelope, exact ECR readback, fresh monitoring and a separate private HTTP probe. `Begin` requires a new operation and independent decision on that plan. | Pre-provisioned cluster `minka-test`, service `minka-test-service`, family `minka-review-service`, two private subnets, reviewed routes, target group, guard and two immutable revisions. No first launch through this path. |
| Observation | `Observe` verifies ECS primary and running task digest, ECR, live source, complete monitoring window, then a fresh signed challenge for 200, 405 and 404. Re-inspect after the probe. Missing evidence cannot pass. | Separate observer key, trusted transport mapped solely to the approved private target, independent source of health, protected task history and log retention. The logical `.invalid` origin never comes from a user. |

Keep scanner reports in the protected process. Only digests, counts and sanitized state belong in an audit export. The witness must bind the exact OIDC claims, effective account policy and run. STS alone cannot prove these. Enforce GitHub repository ID `1515739487`, repository `obahamondev/Minka`, exact approved controller SHA, ref `refs/heads/codex/readiness-review`, audience `sts.amazonaws.com`, issuer `https://token.actions.githubusercontent.com` and separate protected environment subjects. Each environment needs branch protection and independent review.

| Environment | Dedicated assumed role | Authority boundary |
| --- | --- | --- |
| `minka-test-publish` | `minka-test-ecr-publisher` | Only reviewed image reads and publication into the dedicated immutable repository. No deletion or service changes. |
| `minka-test-deploy` | `minka-test-deploy` | Read the selected ECR, service and task identities. Update just the reviewed service to the named revision. No registry writes, provisioning or role changes. |
| Runtime | `minka-test-execution` | ECS agent pulls the single repository and writes restricted log streams. The container has no application role. |

Use the approved role ID and session name `minka`. An operator's full-access role fails this check. The deploy role would be a separate, unprovisioned change. Do not use a previous first-launch proposal as its permission. Before requesting IAM changes, generate separate least-privilege candidates from the transitive SDK paths in a reviewed tools environment. For example, from the repository root, the following commands are proposals only. They were not run. Review the tool version, dependencies, account and data handling before use.

```sh
uvx iam-policy-autopilot@latest generate-policies "$PWD/integrations/aws/upload.go" "$PWD/integrations/aws/registry.go" "$PWD/integrations/aws/principal.go" --region us-east-1 --account "$APPROVED_TEST_ACCOUNT" --service-hints ecr --pretty
uvx iam-policy-autopilot@latest generate-policies "$PWD/integrations/aws/staging_update.go" "$PWD/integrations/aws/fargate.go" "$PWD/integrations/aws/targets.go" "$PWD/integrations/aws/principal.go" --region us-east-1 --account "$APPROVED_TEST_ACCOUNT" --service-hints ecs --pretty
```

Reject unrelated SDK paths such as Lambda, broad access, unscoped writes or missing effective denials. Scope the trust and permission boundaries separately. No IAM policy is installed or validated here.

## Recovery and cost

1. Store `InitializeDeliveryJournal` data outside the checkout and disposable runner. A unique operation plus step reserves the action before submission. Keep a single authoritative database. A copy of the file cannot provide distributed exclusivity.
2. Treat timeout or a lost acknowledgement as uncertain. Read back the manifest and running state. A missing or partial upload with a spent reservation requires reconciliation by the custodian. Never retry a write on ambiguity or extend the original approval.
3. A prior revision still running after a timeout proves no rollback. To report restoration, require an observed candidate failure and newly verified predecessor health. Automatic recovery depends on the [ECS circuit breaker](https://docs.aws.amazon.com/AmazonECS/latest/developerguide/deployment-failure-detection.html). No second update or implicit rollback permission is issued. An unobserved transition stays unresolved.
4. A new deployment with no healthy predecessor stays blocked. A separately authorized first-use incident requires stop and verified cleanup. `VerifyServiceStop` covers recorded tasks and service counts only. Confirm target drain, endpoints, ENIs, networking, images, logs, guard retirement and final billing independently. No deletion occurs here.
5. Require a positive current quote and reserved upper allowance. Up to two concurrent tasks for at most 900 seconds from approval still requires an independent deadline and cumulative-start guard. A replacement storm can exceed two total starts. Account for network hours, registry retention, traffic, logs, taxes and cleanup delays. [Budget alerts can lag](https://docs.aws.amazon.com/cost-management/latest/userguide/budgets-managing-costs.html).

No installation of the protected broker, key custodian, watchdog, OIDC trust, cloud observer or infrastructure is included. A separate infrastructure diff, effective IAM test, cost decision and explicit release approvals are required before any real write.
