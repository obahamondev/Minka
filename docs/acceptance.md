# Acceptance and evidence

[Production closure criteria](specs/production-closure.md) · [Pinned checks and handoff](production-handoff.md). Results below retain their original revision and environment.

[Start the 90-second review](start.md) · [PILOT-42 receipt index](pilot-evidence.md) · [Engineering comparison and decisions](comparison.md)

**Local operator · 30 December 2026.** The [executable acceptance map](specs/local-operator.md) covers a separate template, two isolated synthetic sessions, real Git, build, tests and loopback closure. Its browser test checks that a modified release actor fails even with a recomputed checksum. The [delivery checks](specs/destinations.md#revision-05--local-operator-and-offline-aws-review) exercise the nested SDK module with local transports. These checks cannot clear any live provider or production gate.

**Scope update · 29 December 2026.** The portable macOS path completed two real turns, manifest-bound review and independent build and QA for one synthetic ticket. The strict Linux worker remains a separate gate. This evidence grants no release, funding or provider access. Earlier rows retain their original test scope.

This index covers the 17 approved inputs. **Local** means a process or database actually ran in the development environment. **Hosted** means a public GitHub Actions run has a matching check receipt. **Synthetic** means the named external party or signal was supplied by a local test double. A protocol response cannot establish funding, production access or successful delivery to a real customer.

The [hosted check for 5d10924](https://github.com/obahamondev/Minka/actions/runs/52438790128/job/162216390643) completed all eight required development checks in 230 seconds. The job exercised two database engines, backup in both directions, Docker isolation and offline CDK synthesis. The isolated official App Server was signed out and started no thread. The [saved receipt](sample/ci.json) is scoped to that commit. The [development caller](../.github/workflows/development.yml) has read-only repository access and no release invocation.

| Input | Acceptance criterion | Reproducible evidence | Remaining verification |
| --- | --- | --- | --- |
| README | Try one small ticket without credentials | [Spanish guide](demo.es.md), [saved specification](sample/spec.md), [candidate](sample/main.go.txt), [binary and test receipt](sample/receipt.json) | The generator is a template. Its build and HTTP tests ran locally. Live agent access requires a dedicated worker. |
| 00 | Control owns the seven phases and distinguishes local, staging, production and synchronized completion | [Workflow](../workflows/mvp.yaml), [controller](../internal/engine/controller.go), [receipt boundary](../internal/store/sync.go), `TestAtomicCompletionReceipt` | SQLite verifies rollback of an interrupted confirmation. No hosted release or real tracker acknowledgement. |
| 01 | Scope intake, deduplicate revisions, authenticate events and reconcile a lost reply | [Tracker bindings](specs/trackers.md), `TestSignedInboxAndPoll`, `TestProviderMapping`, `TestSlackScope`, `TestCommentWatermark`, `TestInspectUncertainComment` | The public GitHub Issues read returned an empty page. Other APIs and authenticated writes are synthetic. Live webhook subscriptions and permissions remain unverified. |
| 02 | Classify, explain or park ambiguous tickets and preserve priority | `TestGate`, `TestAmbiguousRoute`, `TestAlternativeRoutes`, `TestRoleBridge` | Routing and malformed decisions checked locally. Triage by a real model is pending. |
| 03 | Compile observable criteria, ordered work, risk, cost and rollback into a reviewable spec | [Design](../internal/phase/design.go), [compiler](../internal/phase/plan.go), `minka plan`, `TestCheckedArchitecture`, `TestSpecCannotWeakenChecks` | The original Linux check used a scripted architect. Live strict Linux execution remains pending. [Portable SPEC](pilot-evidence.md) used a real model in a different worker profile. |
| 04 | Inspect allowed changes independently and bind the candidate to a real Git commit | `TestIsolation`, `TestIndependentCandidate`, `TestTwoRoleProtocol`, [Git snapshot](../internal/pilot/runner.go) | Private files and a local commit were verified. The independent hosted isolation probe ran reviewed probe code. A real supervised developer turn is pending. |
| 05 | Check every requirement on the same SHA and return explicit findings for bounded repair | [QA executor](../internal/engine/quality.go), `TestCheckOutcomes`, `TestScopedRework`, `TestReworkBoundToNewCandidate`, `TestHeadReviewAndCheckBinding`, `TestReadOnlyPullDiscovery` | Local tests cover a seeded Go failure, skipped checks and unchanged patches. Hosted development checks are real. Live QA, independent reviewer and protected project PR are pending. |
| 06 | Pin the final merged source, build proof, SBOM and immutable digest | [Reusable checks](specs/ci.md), `TestProtectedMergeReceipt`, `TestFinalChecksInspectExactSHA`, `TestDescriptorRequiresTrust`, `TestECRLostAcknowledgement` | A local binary and hosted operator image were built. Registry publication, hosted scanning and attestation authentication remain disabled or unverified. |
| 07 | Fence every traffic switch, inspect uncertain writes and verify the recovered target | [Delivery](specs/destinations.md), `TestDeliveryInspection`, `TestSchemaApproval`, `TestExactPromotion`, `TestRollback`, `TestECSRevision`, `TestLambdaVersion`, `TestVercelPreview` | Experimental. Synthetic deployments and probes, real SQLite journal. No cloud account, staging or production changes. |
| 08 | Preserve provenance and independent implementation | [Decisions and references](specs/decisions.md), [module hashes](../go.sum) and pinned CI inputs | No project license has been selected. Review upstream terms before distribution or importing other code. |
| 09 | Handle split, investigation, cancellation, changes, waits, failure and recovery | `TestSplitDependencies`, `TestLinkedChildren`, `TestBoundFeedback`, `TestHistoricalAttempt`, `TestCancellationFencesWorker`, `TestMissedSignal`, `TestDeliveryInspection` | External child creation and real promotion remain operator responsibilities. |
| CROSS-01 | Reject invalid graphs, fence stale claims and keep parked work off the agent | `TestPolicy`, `TestConcurrentFencing`, `TestTickSkipsParkedWork`, `TestArrivalCycleAndRevocation`, `TestLeaseRecheck`, `TestTransientInspection`, `TestTransientRefresh`, `TestExpiredTurn` | Both databases serialize one controller slot. Multiple distributed workers are disabled. |
| CROSS-02 | Commit state, ledger and outbox together. Verify bytes and restore after interruption | [Recovery guide](operations.es.md), `TestAtomicOutbox`, `TestImmutable`, `TestStorageParity`, `TestPortableSnapshot`, [TLS transfer and return](../ci/check-postgres.sh), `TestS3Conditional` | Hosted PostgreSQL and SQLite passed contract tests and preserved ledger and audit history. S3 is a synthetic SDK transport. |
| CROSS-03 | Bound one App Server turn, correlate responses and retain only scoped checkpoints | [Runtime](specs/runtime.md), `TestProtocol`, `TestRuntimeBounds`, `TestResumeBinding`, `TestBoundedAppChannel`, `TestAccountPreflightNoTurn`, `TestNoLiveFallback`, `TestReviewDigestBeforeAdmission`, `TestAdapterCapabilities`, `TestSealedObservation`, `TestReceiptBoundary` | Scripted role sessions. Authorization, real model output and measured usage remain unverified. |
| CROSS-04 | Isolate checkouts, deny unsafe access and separate credentials from execution | [Worker setup](specs/worker.md), [offline containment](../ci/check-sandbox.sh), `TestSeparateRequirements`, `TestUnixOperator`, `TestNoImplicitCredentials` | Hosted container checks passed. The development host denied unprivileged namespace setup. A conforming model worker, scoped authority and independent checker are still required. |
| CROSS-05 | Bind approval to evidence and settle metering conservatively across revisions | `TestTransitiveGate`, `TestRevisionBudget`, `TestInterruptedUsageCarried`, `TestCostHold`, `TestTicketTimingAndUnknownCost`, `TestHealthWindow` | No paid operation or live provider billing. An unmeasured total is null. Held costs remain reserved until a trusted receipt arrives. |
| WORKFLOW-MVP | Validate a strict versioned graph with manual gates and production disabled | [Seven-phase graph](../workflows/mvp.yaml), [two-turn pilot](../workflows/codex-pilot.yaml), `TestPilotPolicy`, `TestPilotRequest`, [project validation](specs/project.md), `TestProjectPins`, `TestBoundProject` | Validation checks structure and policy. Each external service has its own access and readiness checks. |

## Reproduce selected checks

Use Linux with Go 1.26, a C compiler and Git. The first dependency download needs a configured Go module source. The following local checks do not start a model or contact a deployment target.

```sh
go mod verify
go vet ./...
go test -race ./internal/engine -run 'TestCheckOutcomes|TestScopedRework|TestDeliveryInspection'
go test -race ./internal/store -run 'TestConcurrentFencing|TestAtomicCompletionReceipt|TestRevisionBudget'
go test ./internal/tracker -run 'TestCommentWatermark|TestInspectUncertainComment|TestProtectedMergeReceipt'
go test ./internal/agent ./supervisor -run 'TestAccountPreflightNoTurn|TestBoundedAppChannel'
```

Use `go test ./...` for the root suite. The SDK and CDK use [separate Go modules](specs/destinations.md). Hosted SQL checks use a disposable TLS database. A skipped local test supplies no evidence of compatibility. To validate a specific public Actions receipt, follow [the CI guide](specs/ci.md).

## UX and control-plane revision · 29 December 2026

This is the implementation map for the [UI-01 journey](specs/ui.md#recorrido-de-acceso-y-operación). It extends the same 17 inputs above. An acceptance condition below is a requirement, not evidence of a completed feature. Existing workflow identities, receipts and deployment rules remain authoritative.

| Input | Decision | Acceptance evidence required |
|---|---|---|
| README | Ship the control plane as one versioned Linux binary | Start outside the checkout, migrate safely, report health, readiness and available capabilities |
| 00 | Distinguish actor, workspace, project, ticket, workflow revision and agent session | One user can switch projects without cross-project caches, reads, events or grants |
| 01 | Keep login, tracker consent and repository scope separate | Probe read permissions, bind the exact target, preserve a local-only choice and deduplicate confirmed creates |
| 02 | Save missing context and typed questions before triage | A retry restores the wizard or pending question and does not create a second ticket |
| 03 | Keep approved specs immutable | A material change records its base, justification, diff, impact, alternatives and authorized new revision |
| 04 | Restrict each agent to its pinned checkout and task | A sanitized commit identifies ticket, phase and revision. No user credential reaches the worker |
| 05 | Keep acceptance evidence independent of the proposer | New candidates invalidate dependent checks and retain historical attempts |
| 06 | Compile static UI into Go at release build time | Verify the exact binary and embedded assets without a runtime Node process or privileged worker |
| 07 | Keep environment readiness, approval and observed deployment distinct | A missing destination or credential blocks delivery. Offline synthesis grants no traffic switch |
| 08 | Track original assets and upstream module provenance | Pin and verify identity libraries. Preserve attribution, license decisions and the public evidence register |
| 09 | Treat a question, change, rejection and resumption as distinct events | An answer references its current input and version. Only affected dependents are replanned |
| CROSS-01 | Go alone schedules the pinned DAG | One confirmed ticket creates one admission intent. Waiting releases agent capacity. Stale epochs fail |
| CROSS-02 | Persist identity and onboarding separately from existing run evidence | Migrations are transactional, retries survive restart and every resource lookup includes its tenant scope |
| CROSS-03 | Keep the two optional helpers outside execution roles | Scope guidance cannot act. A cached, cited summary can miss without blocking an execution |
| CROSS-04 | Require explicit bootstrap, sessions, role checks and the isolated supervisor | Reject CSRF, revoked sessions, crossed scopes and unverified worker authority before any action |
| CROSS-05 | Bind policy, budget, approval and events to revision and intent | SSE resumes without double counting. Costs and ETA without observations stay unknown |
| WORKFLOW-MVP | Preserve all seven phases and their gates | List, map and board read the same versioned workflow. An incomplete installation cannot claim completion |

The [project contract](specs/project.md), [tracker scopes](specs/trackers.md), [worker boundary](specs/worker.md), [runtime](specs/runtime.md) and [packaging](specs/ci.md) describe the same decisions. The real two-session pilot remains the prerequisite for integrated UI implementation. Identity, onboarding and read APIs may proceed independently.

## Design-review package revision · 29 December 2026

The [design-artifacts delta](specs/design-artifacts.md) adds D01–D06 to existing requirements; they are pending acceptance, not evidence. Map to 03 (technical spec plus semantic architecture, ER and functional brief; validated before Development), 04/05 (same revision and independent QA), 08 (official vendor icons with provenance and license), 09 (impact/diff across four artifacts and scoped replan), CROSS-01/02 (gate and immutable manifest), CROSS-03 (bounded structured output; small agents consume typed events without mutation authority), CROSS-04 (tenant/auth and sanitized exports), CROSS-05 (review binds digest and cost), WORKFLOW-MVP and UI-01 (document reader, architecture/ER/overview, icon rendering, approval, links and single-binary packaging). No stage is marked live merely because its documentation or a rendered design exists.

### Evidence added for design and onboarding

These results qualify the pending criteria above. The scope of each check is explicit so that partial coverage cannot be mistaken for a live deployment.

| Criterion | Evidence | Remaining verification |
|---|---|---|
| D01 | [One CAT-17 answer](../testdata/catalog-design.json), [compiler and manifest verification](../internal/phase/review.go), [tamper tests](../internal/phase/review_test.go). Every required file is hashed and checked against the revision. | Live architect answer |
| D02 | Embedded [official HTML5 asset and provenance](../internal/design/icons/NOTICE.md), category fallback, directed API, webhook, enqueue, consumer and read flows, SVG and offline HTML with text controls. | Additional cleared vendor marks, browser interaction and dedicated PNG export in the product |
| D03 | [ER projection](sample/catalog/data-model.svg), key/type/cardinality and dangling-reference checks. The pilot contract exercises a stateless package. | Observed database reconciliation |
| D04 | [Scoped review download](../internal/console/designs.go), both document languages and exact manifest links from ticket history and inbox. [Journey test](../internal/console/journey_test.go) denies sibling projects and revoked readers. | Keep the GitHub evidence and user-facing links scoped to the same project. PDF export is optional |
| D05 | [Changes across all four views](../internal/phase/review_test.go), [workflow closure](../internal/guidance/plan.go), [affected tasks and checks](../internal/phase/impact_test.go), [review before revision](../internal/console/candidates.go) and [stale and missing review rejection](../internal/engine/review_test.go). The staged and accepted digests must match. Historical designs remain readable under current membership. `TestRevocationCancelsPendingReview` covers revoked authors. | Live replan and reuse of unaffected agent outputs. A local revision gets a fresh inbox run |
| D06 | [CLI smoke check](../ci/check-console.go) runs a packaged Go operator with TLS, pinned session, duplicate confirm, local inbox, ten verified files, SSE resume and revoked export. | Independent operator infrastructure, two authorized model sessions, integrated SPA and verified hosted installation |

The identity, onboarding and review paths are covered by `TestCredentialsAndCallback`, `TestScopedJourney`, `TestAdmissionRecovery` and `TestSchemaAndExpiry`. The login providers use signed synthetic identity responses. No external user or tracker connection was made. The [operator backend](../supervisor/operator.go) implements authorization, reservations and process containment. It still requires site-specific authority, isolated transport and Linux containment. Tests cannot supply those capabilities.

### Tracker and identity evidence

| Criterion | Verified locally | Outstanding |
|---|---|---|
| 01, CROSS-04 | [Per-actor probe and migration tests](../internal/console/connections_test.go) cover current grants, private files, role isolation, expiry, restart, branch movement and existing identities. [Transport tests](../internal/tracker/connection_test.go) validate the GitHub publisher and read responses for GitHub, Jira and Linear. | Real operator grants, Jira board and Linear project selection |
| 01, WORKFLOW-MVP | [First issue recovery](../internal/console/issues_test.go) records one synthetic POST, a lost acknowledgement, restart with zero network requests, read-only receipt recovery and one queued SQLite intake. Only the creator can reconcile. | Real creation and continuous synchronization. This path never runs the model |

### Scoped evidence and packaging

[Activity projection](../internal/console/activity.go) exposes per-revision state time, attempt evidence and ticket-wide accounting. `TestObserveSeparatesRevisionFromTicket` checks settled versus reserved totals across revisions. `TestActivityFromScopedLedger` and `TestPublicAttemptProjection` check access revocation, clock skew, subcounts and removal of private provider fields. The [static Linux package](operator-kit.es.md) contains a loopback smoke tool. Monitoring renders recorded events and costs only when supplied. Live billing, hosted observability and a complete supervised run still require independent verification.

## Operational product release · 29 December 2026
[Release acceptance SPEC-18 revision 03](specs/production-readiness.md) supersedes the earlier fixture-only milestone as the delivery objective. R1, R2, R3, R4 and R5 remain pending unless their specific live evidence is recorded. Maintain a release matrix with exact commit, real model/session usage, real tracker/identity checks, authenticated UI interaction, audit/recovery evidence, CI run and the isolated workload deployment URL/receipt. Never upgrade historical synthetic/fixture tests or static demos into live evidence.

### Revision 04: real multi-component catalog
R5 accepts a new catalog application delivery only when the approved candidate is actually deployed with Vercel frontend and Go API, separate Supabase PostgreSQL and private storage, authenticated synthetic CRUD and storage smoke, authorization denial and persistence verified. The bounded stateless PILOT-42 is R1 preflight evidence, not this release.

### UI-01 · scoped review and load

[31 hosted Chrome checks](https://github.com/obahamondev/Minka/actions/runs/52513329492/job/162464262199) at `9322b6f` include two actors, an exact approved design, a new revision and confirmation that the author received the decision. [Go and PostgreSQL](https://github.com/obahamondev/Minka/actions/runs/52513329501) include the [105-request inbox test](../internal/console/review_index_test.go) with role, expiry and cross-tenant checks. The [2D browser measurement](console-ui.md#performance-at-1000-tickets) covers 20 samples with 1,000 initial tickets and 20,000 events. All three p95 values met the UI-01 thresholds. This workload uses synthetic inputs and a private local service.

## Release evidence register

Each entry points to the workflow that exercised that path. A green check covers only the named inputs. No cloud deployment, live tracker mutation or model turn is triggered by these checks.

| Gate | Recorded evidence | Required next evidence |
| --- | --- | --- |
| R1 | [Portable protocol and import checks](https://github.com/obahamondev/Minka/actions/runs/52475529386) on `aeb7bae`. The [operator path](pilot-execution.md) requires a reviewed manifest and a distinct development turn. | A complete, reviewed receipt with separate turns and independent CI for the model candidate. Keep the Linux worker decision separate. |
| R2 | [26 browser checks](https://github.com/obahamondev/Minka/actions/runs/52502963847/job/162429282791) on `6a931da` verified [the installed console](evidence/README.md), keyboard interaction, WebGL and fallback, mobile focus, idempotent recovery, SSE and revocation. [Native ARM64 package](https://github.com/obahamondev/Minka/actions/runs/52500758491/job/162429729224) on `e76801d` checked the embedded app, ten design files, event resumption and logout on macOS 15. | Reconcile a real worker-led run through the same authenticated UI. |
| R3 | [Two accounts](https://github.com/obahamondev/Minka/actions/runs/52473022102) on `5310243`. Denial before grant, role update, access revocation and SSE termination. [Tracker tests](https://github.com/obahamondev/Minka/actions/runs/52474426847) use controlled HTTP responses. [Read-only imports and revision review](https://github.com/obahamondev/Minka/actions/runs/52480769979) on `7381eee` exercise three provider contracts, revocation, concurrent changes and a second reviewer. [Access check](provider-setup.md) tests registration and the private binding without sending credentials to a provider. | Register each login app, grant separate minimal tracker access to a designated test target and record consent, sync, change and revocation. |
| R4 | [Policy simulation and approval](https://github.com/obahamondev/Minka/actions/runs/52502963847/job/162429282791) verified a second account, history refresh and read-only prior tickets. [Authenticated browser review](https://github.com/obahamondev/Minka/actions/runs/52473022102) exercises creator preview and independent approval of a revision. [Go checks](https://github.com/obahamondev/Minka/actions/runs/52474426847) cover stale, replayed and blocked edits. [Two independent decisions](evidence/README.md#3-review-a-change) on `35fc140` pinned the initial and replacement manifests for a synthetic catalog and retained the initial reader. | Reconcile recovery and metering against a supervised run with actual outputs. |
| R5 | [Staging receipt checks](https://github.com/obahamondev/Minka/actions/runs/52500758466/job/162421773033) exercised controlled HTTP responses only. The [protected archive](catalog-execution.md#archive-a-protected-staging-check) requires an actual release. [PostgreSQL isolation](https://github.com/obahamondev/Minka/actions/runs/52475529386) and [adapter validation](https://github.com/obahamondev/Minka/actions/runs/52475529394) on `aeb7bae`. Candidate, staging and authenticated smoke jobs were skipped. | [Generate CAT-18](catalog-execution.md), validate its exact commit, review the release inventory and verify two-user persistence and private file access on the isolated target. |
