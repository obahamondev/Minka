# Review a console admission for the Linux pilot

**Disabled.** This implements development and isolated tests of proposal `sha256:9719d114f9428f49e55eacb2e9175cf502e354651c0f336047fcc509c1f1f8cd` against [the reviewed base](https://github.com/obahamondev/Minka/tree/b7920409fe26c828e2ddf323612973f7a5115db4). The digest identifies the original proposal bytes. The decision permits zero additional spend, model turns, permissions, migrations and remote effects.

The [production criteria](production-closure.md) still apply. `minka handoff-review` compares an existing `console-v1` intake with `codex-pilot-v1`. The only success is a disabled receipt. There is no HTTP route, transport, permit writer or activation option. The command never starts the supervisor, opens its socket, contacts a tracker, checks out code, reads provider credentials or mutates either database.

## Eligible records

1. Use a clean VCS-stamped Linux controller and stop the control service cleanly. The original private control directory must be exclusively lockable. A backup, unfinished journal or WAL requires separate recovery. Keep the worker metadata, work directory, checker, socket, grant directory and control state disjoint.
2. Select the exact current local ticket revision and digest. Its creator still needs project editor rights. The named reviewer must be a different current admin or owner. An independently assigned operator reference pins the intended authority by digest. A reference cannot prove that the operator exists or consented.
3. Use an explicit [read-only GitHub import](../provider-setup.md#github-test-without-issue-creation). The original actor, grant revision, selected resource, branch head, probe, synchronized page, issue, source revision, ready status and clear dependencies must agree. The read reference must remain available. The local evidence expires with the earliest of the ten-minute probe, fifteen-minute observation window and original run deadline. The reader cannot attest to remote changes since the observation. Other provider probes currently lack an independently verified Git head.
4. The active policy, membership, draft, original delivery and queued run must still match. Open changes, an existing design, uncertain effects, any prior attempt or reservation, a revoked policy, missing audit data or a replaced head prevent a review. No historical approval transfers.
5. The pilot accepts a narrow loopback HTTP contract. It fixes the base to `18aa8b079a5f5f251788b77a7f87091be63d31f0` (`engine.Base`). The observed head and project policy must both match. **An ordinary TEST repository at another SHA is ineligible.** Keep its real head and collect I1/I2 independently. Supporting a new checkout base requires separate review.

The exact policy uses the registered model and project, manual approval, target `local`, build `go-binary`, one file `main.go` and the ordered checks `TestReadiness`, `TestMethod`, `TestUnknown`. It requires two turns as a ceiling, one attempt, zero pilot rework and zero cloud spend. The comparison graph carries the project's smaller wall and token limits. No budget is reserved. The intake graph and its profile remain unchanged.

The operator-authored draft must account for the entire requirement and all expected results. For example, the synthetic test uses the following fields.

```json
{
  "title": "Inspect service availability",
  "context": "Loopback Go HTTP service. No storage, network calls or deployment.",
  "requirements": ["GET /healthz returns 200 with a JSON status of healthy"],
  "criteria": ["HTTP 200 application/json status=healthy", "HTTP 405", "HTTP 404"]
}
```

The context is exact. A different endpoint or JSON status must satisfy the [bounded grammar](../../internal/pilot/plan.go) and its derived criteria. These check GET, POST and a missing subpath. Extra instructions or ambiguous requirements fail closed. The title stays in the draft commitment. Remote descriptions never become instructions.

## Compare offline

Use controlled private shell variables. Obtain the local IDs and revision digest from the selected ticket. Supply only private paths and the independent operator reference. Keep output in a new private file. The worker profile contains the [registered metadata](worker.md), including the account alias and distinct image digests. Its presence establishes no isolation or model authorization.

```sh
set -eu
umask 077
set -C
review_admission() {
  minka handoff-review -state "$CONTROL" -tracker-bindings "$GRANTS" \
    -worker "$PROFILE" -operator-ref "$OPERATOR_REF" \
    -workspace "$WORKSPACE" -project "$PROJECT" -ticket "$TICKET" \
    -actor "$ACTOR" -reviewer "$REVIEWER" \
    -revision "$REVISION" -revision-digest "$REVISION_DIGEST" "$@"
}
review_admission > "$PRIVATE/review.json"
PIN=$(jq -er 'select(.status == "disabled" and .execution_authorized == false and .live_verified == false) | .review_digest' "$PRIVATE/review.json")
review_admission -expect "$PIN" > "$PRIVATE/recheck.json"
cmp "$PRIVATE/review.json" "$PRIVATE/recheck.json"
```

The original delivery key identifies the admission across retries. The digest additionally covers controller, tenant and identities, revision, normalized draft, read evidence, membership, policy, both graphs, destination, checkout reference, budget and independent tests. Compare against a separately retained trusted pin. Never regenerate the trusted pin just to pass a comparison.

- A busy or incomplete store must remain untouched. If only the local acknowledgement was lost, the ordinary console startup reconciles committed admissions through the original inbox. Preserve all records. An uncertain external effect still requires independent investigation.
- An expired observation or changed identity, policy, grant or checkout invalidates the earlier digest. Do not silently refresh approvals. Removing the reader blocks inspection.
- An exit of zero covers the comparison only. The private Go consistency checker also rejects stale epochs, missing installation references, wrong or expired decisions and altered design files. Its test records have no authority. It accepts no evidence from the CLI or web service.

## Reproduce the contract tests

Use a clean review checkout on Linux with Go 1.26.12, Git, CGO, a C compiler and a populated locked module cache. The second command builds and invokes the controller in a temporary directory. Only the provider replies and independent operator records are synthetic. The HTTP handlers, membership checks, SQLite commits, restart and receipt comparison use the application code.

```sh
GOPROXY=off go test -race -mod=readonly -count=1 \
  -run '^Test(ClosedAdmissionIsSingleAndImmutable|ReadClosedAdmission|ReviewLanguageDoesNotAdmitTrackerTickets|DisabledReviewPinsAndRejectsDrift|EvidenceConsistencyNeverGrants|HandoffCommandHasNoMutationOrApprovalOptions)$' \
  ./internal/store ./internal/console ./internal/codexpilot ./internal/handoff ./cmd/minka
GOPROXY=off go test -race -mod=readonly -count=1 -tags=handoff_cli \
  -run '^TestHandoffReviewBinary$' -v ./internal/console
```

| Criterion | Boundary still open | Required independent evidence |
| --- | --- | --- |
| I1 | Provider identity | TEST owner verifies real callback, linked user, session rotation, revocation and tenant denials. |
| I2 | Tracker | TEST owner corroborates the bounded import, replay, reconciliation and permissions with the provider. |
| W1 | Installation | Operator proves a dedicated isolated host, delegated cgroup, immutable launcher and checker, tool containment, authorized transport and allowance. |
| W2 | Worker | After separate authorization, independently verify exact admission, lease, SPEC manifest and human decision, isolated development and build and QA on one SHA. |
| S1 | Staging | Release owner exercises the full path, failure recovery and observability on an approved staging target. |
| P1 | Production | Release owner approves the exact candidate, costs and rollback, then records the deployed URL, independent smoke and monitoring. |

None of these gates advances from a disabled receipt. A future transport, schema or permissions change requires its own review, including crash tests at each write, mutually exclusive attempts, fresh authorization and reconciliation after lost acknowledgements. Rollback consists of retaining the previous controller and quarantining review files. This command creates no run or database state to reverse.
