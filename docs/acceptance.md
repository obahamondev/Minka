# Acceptance and evidence

This index covers the 17 design inputs. Each row identifies a check that can be inspected in the repository and the limit of the current evidence. A passing protocol test uses scripted responses. An external integration needs its own observed receipt before it can be described as verified.

| Input | Acceptance criterion | Evidence in this branch | Remaining verification |
| --- | --- | --- | --- |
| README | A ticket can be tried locally without infrastructure | [Spanish walkthrough](demo.es.md), [sample specification](sample/spec.md), [candidate](sample/main.go.txt) and [Go receipt](sample/receipt.json) | The example uses a deterministic template. Live agent access is gated separately. |
| 00 | Durable control owns seven phases and distinguishes local, staging and production completion | [Controller](../internal/engine/controller.go), [workflow](../workflows/mvp.yaml), [completion rule](../internal/store/sync.go), `TestCLIApprovalResumeAndRestore` | A hosted run with verified release and tracker receipt is pending. |
| 01 | Scope intake, verify events, deduplicate revisions and recheck eligibility | [Tracker contracts](specs/trackers.md), `TestSignedInboxAndPoll`, `TestProviderMapping`, `TestSlackScope`, `TestInboxAndStale`, `TestTransientRefresh` | Public GitHub Issues returned an empty page during the live read. Other mappings use HTTP fixtures. No live webhook, OAuth scope or comment delivery was exercised. |
| 02 | Classify or park the ticket without overriding priority | `TestGate`, `TestAlternativeRoutes`, `TestRoleBridge` | Typed decisions and synthetic routing. A live triage session is pending. |
| 03 | Bind approval to observable criteria, plan, risk, budget and rollback | [Design contract](../internal/phase/design.go), `TestPlanBoundaries`, `TestSpecCannotWeakenChecks`, `TestTwoRoleProtocol` | Scripted architecture response. A real architect session needs an authorized worker. |
| 04 | Limit writes, inspect the actual diff and pin candidate identity | `TestIsolation`, `TestIndependentCandidate`, `TestTwoRoleProtocol`, [Git record](../internal/pilot/runner.go) | Private files and a real local Git commit are covered. OS containment and a live developer turn remain unverified. |
| 05 | Bind independent QA and review to the candidate SHA. Reject failing or missing checks | `TestReworkBoundToNewCandidate` exercises a real Go failure followed by a new candidate. `TestCompleteResults` and `TestHeadReviewAndCheckBinding` cover incomplete and stale evidence. | Hosted checks, a live QA agent and independent human review remain pending. |
| 06 | Verify the final source and immutable artifact before promotion | [Reusable Actions jobs](specs/ci.md), `TestDevelopmentProof`, `TestRedCI`, `TestDescriptorRequiresTrust`, `TestECRLostAcknowledgement` | Local binary built. [Hosted development CI](https://github.com/obahamondev/Minka/actions/runs/52421600045) passed and the CLI verified its receipt. Image scanning, release attestation and ECR publication remain unverified. |
| 07 | Deny stale promotion, inspect uncertain writes and roll back to a verified target | [Delivery boundaries](specs/destinations.md), `TestExactPromotion`, `TestLostDeployReceipt`, `TestRollback`, `TestVercelPreview`, `TestECSRevision`, `TestLambdaVersion` | Experimental transports and synthetic probes only. No staging or production changes. |
| 08 | Preserve provenance and original implementation | [Decisions and source references](specs/decisions.md), module checksums | Reassess notices if reference code is imported in future. |
| 09 | Handle alternatives, dependencies, cancellation, rework and waits | `TestSplitDependencies`, `TestAlternativeRoutes`, `TestCancellationFencesWorker`, `TestEventAndResume` | Local scheduler with synthetic external events. Real event delivery remains pending. |
| CROSS-01 | Reject unsafe DAGs, claim once and fence stale workers | `TestPolicy`, `TestPilotPolicy`, `TestConcurrentFencing`, `TestTickSkipsParkedWork`, `TestArrivalCycleAndRevocation` | SQLite single-writer profile. No distributed worker deployment. |
| CROSS-02 | Keep state, event and outbox atomic. Verify stored bytes and restore after interruption | `TestAtomicOutbox`, `TestImmutable`, `TestOutboxAck`, `TestCLIApprovalResumeAndRestore`, `TestS3Conditional` | SQLite and local files verified. PostgreSQL needs a disposable TLS database. S3 uses a synthetic transport. |
| CROSS-03 | Correlate bounded App Server sessions, isolate roles and retain checkpoints | [Worker boundary](specs/runtime.md), `TestProtocol`, `TestRuntimeBounds`, `TestResumeBinding`, `TestTwoRoleProtocol` | Real App Server authentication, model behavior and observed quota are unverified. |
| CROSS-04 | Require OS isolation, scoped authority and restricted file access | `minka doctor`, `TestCheckedInputs`, `TestIsolation`, `TestNoImplicitCredentials`, `TestNoTicketTextOrUnknownTokens` | Negative checks passed. Namespace creation was denied on the test host. A validated worker and independent test sandbox are required. |
| CROSS-05 | Require exact grants, cost holds, time limits and evidence before retry | `TestGrantAndUnknown`, `TestCostHold`, `TestSpendAndDeadline`, `TestUnmeteredStops`, `TestEventAndResume`, `TestNoBlindWrite` | No cloud costs or provider subscription consumption measured by Minka. Billing and real recovery need separate verification. |
| WORKFLOW-MVP | Parse a strict versioned graph, with production disabled and manual gates | [Full fixture](../workflows/mvp.yaml) and [bounded provider pilot](../workflows/codex-pilot.yaml) both support `minka validate -workflow FILE` | Validation establishes graph structure and policy only. |

## Reproduce selected checks

Run at the repository root on Linux with Go 1.26 and a C compiler. The first dependency download requires a configured Go module source. Local checks do not invoke a model.

```sh
go mod verify
go test ./internal/codexpilot -run 'TestTwoRoleProtocol|TestSpecCannotWeakenChecks' -v
go test -race ./internal/store -run 'TestConcurrentFencing|TestAtomicOutbox'
go test ./internal/engine -run TestReworkBoundToNewCandidate
go test ./cmd/minka -run TestCLIApprovalResumeAndRestore
```

For the broader suite, run `go test ./...`. The AWS SDK and CDK are separate Go modules. Their offline checks are listed in [delivery integrations](specs/destinations.md). `TestPostgresContract` skips unless an isolated database has been explicitly configured. A skipped test supplies no evidence of compatibility.
