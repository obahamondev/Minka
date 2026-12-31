# First use in Virginia

**Offline review only.** The new journal accepts the all-zero laboratory account. It has no deployment command. The installed Mac app, the protected SDK uploader, the released workflows and the old template locks are independent. A passing rehearsal authorizes zero AWS calls. This branch contains no AWS trust grants or workflow changes.

## Reproduce

Use the pinned module cache, Go 1.26.12, CGO and SQLite prerequisites from [the delivery guide](DELIVERY.md). Run from `integrations/aws`.

```sh
export GOPROXY=off GOTOOLCHAIN=local GOWORK=off GOFLAGS=-mod=readonly
go test -count=1 -vet=all -race -timeout 90s -v -run '^TestFirstUse' .
go build -trimpath -buildvcs=false -o /tmp/minka-first-use-review ./cmd/minka-first-use-review
```

The seven `FIRST_USE_TRACE` lines are audit projections from the actual temporary database after replay and signature checks. They use ephemeral test keys and an anonymous SDK transport in memory. A projection alone cannot prove a provider action or grant. No application binary from the fixture runs.

For the separate historical check, put the original `service.tar`, its exact job receipt as `proof.json`, and the four sealed `MinkaTest{Guard,Registry,Network,Service}.template.json` files in a private directory. Run the command with that directory as its only argument. Exit 3 means the exact inputs matched and release is blocked. Exit 2 means the review inputs were refused. The command has no success exit that enables a release. It never submits a template.

## Pick the right operation

| Operation | Entry condition | Completion |
| --- | --- | --- |
| ECR_ONLY | Dedicated private repository was absent. First arm an independent safety and cleanup authority. | Upload the exact SERVICE once, verify unmodified manifest bytes, remove only that digest, verify empty, remove the repository without force, verify absence, retire the guard independently, reconcile cost. No compute authority. |
| INITIAL_DEPLOY | No predecessor. A fresh, independently reviewed stack has exactly zero tasks, a new immutable definition, a private network and a circuit breaker with rollback disabled. | Scale to one, verify running digest, healthy target and separate HTTP 200/405/404 checks. Stop and clean up even after success. Failure calls for compensation. A failed first launch never produces a rollback receipt. |
| Existing service update | A previous revision is COMPLETED, healthy and eligible to restore. | The [existing controller](staging_update.go) retains its native rollback requirement. Confirm restoration by independent observation after failure. |

Each first-use operation has its own signed plan hash. The journal binds the ticket revision, design, separate CHECK and SERVICE digests, candidate, build/QA, scanner statement, original SBOM, target, reviewed changes, publisher decision, quote, exclusive spend hold, watchdog, authority pins and fence. The signed publication alone cannot approve scaling a service. The initial path uses a separate reviewer signature on each scoped operation and an independent attestor. The observer, safety controller and guard retirement authority have distinct keys.

The SQLite transaction holds the single TEST slot through settlement. Each request consumes a unique signed claim and references its independently witnessed predecessor. A response lost before commit requires reconciliation against that head. Restart cannot allocate a second slot or reuse a consumed identity. A lost write response must be resolved by reading the same resource. Never infer absence from a timeout, access denial or incomplete pagination. A partly uploaded layer stays unresolved until independently accounted for. The separate protected publisher lease is rechecked at each write.

At most one desired task, two concurrent tasks and two cumulative starts are in scope. The signed start inventory, not the service maximum percentage, must prove this. An unknown or extra start invalidates success and requires independent intervention. Forward authority lasts at most 600 seconds. A start needs more than 30 seconds left. The timer rehearsal records one signed stop-only demand in the two scheduled safety windows beginning at T+600 and T+720. A secondary signal does not repeat a pending stop. Verify zero demand, no pending or running tasks, every known task stopped and targets drained by T+900. A launch that never started a task requires an explicit independent zero-start report. A late stop or teardown over an hour is an incident even if eventually clean. Retirement and billing are separate. A missing bill is unresolved, not a zero charge.

## Registry expiry rehearsal

The dedicated ECR safety path can reserve the removal of **one verified manifest** while the forward controller is unavailable. Its pinned key differs from the ECS stop, publisher, cleanup, observer and retirement keys. It requires the independent witness signature, the same signed publication and ledger slot, the creation time and run tags of the original repository, plus two new complete inventories. Each inventory checks the original OCI bytes using `BatchGetImage` by digest. Background scan status and last-pull timestamps do not identify an owner. A different creation time, image push time, manifest body, extra tag, incomplete page, archived image or unconfirmed layer keeps cleanup blocked.

The test timer takes at most one reservation between T+600 inclusive and T+840 exclusive, with a five-second check window and a signed T+900 removal deadline. Concurrent alarms across two SQLite handles share the same fence. A slow first check makes no reservation. A second check at T+720 may then proceed. A missing response **after** reservation permits observation only. A late confirmed digest removal records an incident. The timer has no repository, IAM, stack, service or guard removal authority. A separately authenticated cleanup actor must own stack teardown and the independent observer must confirm absence.

The preview is private to the package. Its only transport implementation is in a test file. Only a synthetic client receives the serialized `BatchDeleteImage` request. The rehearsal pins and plan format are v2. Prior private traces stay on their original revision and confer no authority to reuse a slot.

A future AWS run requires a separate bounded ECR-specific guard deployment and independent state custody that survives runner loss. Two matching inventories do not make an ECR deletion conditional on repository generation. Prove exclusive write control for the whole window including denied replacement, retagging and cross-role writes before permission can be considered. Admit only the exact test ARN, the dedicated version, readback operations and a digest-bound removal broker. No `DeleteRepository`, force or tag fallback on the timer. If any external writer remains possible, keep the operation blocked. No stored key, scheduled invocation, real role, stack or provider lease exists in this rehearsal.

## Identity boundary

The [public repository](https://api.github.com/repos/obahamondev/Minka) was created on 2026-12-28. GitHub documents [immutable subjects](https://docs.github.com/en/actions/reference/security/oidc#immutable-subject-claims) as the default after 2026-07-15. The sealed preview still contains name-only trusts in Guard/CleanupRole, Registry/Publisher and Service/Observer. The inspector flags these. No account or repository customization was changed or inferred.

For stage `publish`, require this exact subject.

```text
repo:obahamondev@83485107/Minka@1515739487:environment:minka-test-publish
```

The same immutable namespace applies separately to each environment in the table. Reject name-only fallback and wildcard trust. Require a pinned issuer key, RS256, issuer `https://token.actions.githubusercontent.com`, audience `sts.amazonaws.com`, numeric owner and repository IDs, exact repository, public visibility and branch ref `refs/heads/codex/readiness-review`. The proposed direct workflow path is `.github/workflows/minka-test-initial.yml` at the approved commit. Only a direct, GitHub-hosted, manual run at attempt one would qualify. The workflow does not exist in the reviewed source. An environment subject alone does not authenticate a branch. Before any live integration, verify the effective subject settings, environment branch protection, required reviewers, workflow revision and dispatch availability independently. Do not create a workflow or change the default branch as part of this review.

| Protected TEST environment suffix | Proposed dedicated role suffix after `minka-test-` | Scope to verify |
| --- | --- | --- |
| guard | guard-provisioner | Create only the approved, dedicated safety stack under a scoped execution role. |
| provision | provisioner | Reviewed create-only change sets for named stacks. Exclude network and service entirely in a registry trial. No replacements, shared resources or ad hoc role editing. |
| publish | ecr-publisher | Only the exact registry, original configuration, layer, manifest and readback. No deletion or task actions. |
| initial | initial | One reviewed desired-count change on the exact TEST service. No task definition changes or role passing. |
| observe | observer | Scoped status, digest, inventory and independent private probe evidence. No mutations. |
| stop | stop | Demand zero for the recorded service. A separately pinned timer principal can only request the safety stop. |
| cleanup | cleanup | Remove only owned resources in reverse order. No force, prefix deletion, guard removal or unrelated registry access. |
| retire | guard-retirement | Separate authorization after physical absence of owned work resources. |

The offline check matches the role exchange metadata to a separate STS caller readback. It checks the assumed role ARN, role ID, session name, exact subject, audience, a maximum 900-second session and a caller check no more than 30 seconds old. The live identity broker, AWS issuer-key lifecycle, approved policy boundaries and actual STS exchange have not been installed. Do not inherit environment or operator credentials. The operator's account-wide role is ineligible. A runner must not hold the cleanup or provisioning role while publishing. Do not pass static credentials to a job, ticket, app, artifact or log.

Generate independent policy candidates from reviewed SDK paths using the [IAM Policy Autopilot commands](DELIVERY.md) in an authorized tools environment. Validate resource boundaries and effective denials before any decision. Neither IAM alone nor a cost alarm enforces a specific image digest, an exact ECS field update or a spend ceiling.

## Single next integration under consideration

Limit the next decision to a temporary private registry in `us-east-1`. Exclude ECS, ALB, VPC, EC2, a public endpoint, the production controller, model calls and deployments. Even this path needs an independently attested guard for registry cleanup. The existing sealed Registry template imports Guard, whose timers are disabled and whose stop function only drains ECS. It cannot be reused unchanged. No activation by removing `NoExecution`.

Before review, obtain a fresh SERVICE from a current synthetic ticket with independent build and QA, original SBOM, raw scanner evidence from a current database, and an exact unexpired grant bound to that artifact. LAB-1 r2 is evidence of an [ARM64 qualification job](https://github.com/obahamondev/Minka/actions/runs/52990685487/job/164072234206) only. The uploader rejects both its archive and manifest. A retag or an equivalent rebuild is insufficient.

Require a fresh identity, exact name absence and targeted checks for registry scanning, replication, automatic signing and surrounding automation. Bind all effects and estimated costs before review. Reconfirm that no existing role or shared identity provider must be edited. Deny a shared provider or any unpriced dependency. The proposed repository is `minka-test-service`, private, encrypted, immutable with no exclusions and no forced deletion. Use one run-scoped tag as an index. Verify original bytes by digest. Two complete inventories must include all image and tag states, versions, run ownership, and no other content. A missing receipt or billing entry keeps the trial unresolved.

Only a fresh approved role and resource diff, guarded cleanup rehearsal, explicit monetary limit and separate human authorization can change the outcome. No current approval is requested by this document.
