# Nuxt live control-plane console

The console serves the private Go control API and Nuxt from the same origin. A model pilot and a deployment each need separate evidence. The UI displays the server's real capability, queued/blocked state, revision, unknown usage and missing artifacts. It does not run an agent, manufacture a deployment URL, infer a cost or bypass a required approval.

## Build and operate

From the repository root (Node 22.17+; Go 1.26.12):

```sh
cd frontend
npm ci --ignore-scripts --no-audit --no-fund
npm run typecheck
npm run build
cd ..
go test ./internal/console
mkdir -p bin
CGO_ENABLED=1 go build -mod=readonly -trimpath -o bin/minka ./cmd/minka
```

The `frontend/bundle` directory is embedded using `go:embed`. A source-only tree still compiles, but reports `ui=false`; `npm run build` creates the index, versioned assets and an exact inline-script CSP hash manifest. The bundle includes self-hosted fonts and third-party notices in `/_minka/notices.json`. The Go binary never launches Node. It serves HTML on `/`, JSON capabilities at `/api/v1/capabilities` (or `/` with explicit JSON Accept), restricted assets under `/_minka/`, and retains same-origin TLS, Secure session cookies and server-side authorization. No external assets, raw credentials or permissive `unsafe-inline`/`unsafe-eval` directives are required.

Initialize a local operator account and launch with `minka serve` according to [the control API guide](console.md). Bind only an appropriate private address and trust the exact operator-issued TLS certificate. Production runtime and access are still separate prerequisites.

## Resume setup

Settings follows the authenticated `GET /onboarding` response in English or Spanish. Select a workspace, select a project, set its policy, check the tracker and preview the first ticket. A new local project keeps tickets in Minka. A registered provider requires a separate user and project binding. Read access only enables the authorized read and import flow.

Workspace and project choices survive sign-in. If a policy is missing, return to its setup form. Only committed setup steps and server previews persist. Unsaved form fields stay in memory. A fresh preview must match the project, policy version and digest before it can be confirmed. Reopening a saved draft cannot publish an external issue. Expired connections lead back to verification. A recorded ticket opens its inspector, where worker authorization remains a separate check.

## Browser acceptance

After compiling the packaged binary, run a temporary browser test (Chromium installed):

```sh
cd frontend
MINKA_BINARY=../bin/minka node scripts/smoke.mjs
```

The script generates a disposable local owner and other actor, validates the generated loopback TLS pin, logs in through the real UI, creates a scoped workspace/project, pins local policy, previews and confirms a local synthetic test ticket, inspects the actual queued result and reloads. It tests SSE reattachment, language/theme, saved preview recovery, scoped timeline export, a second actor denied before grant, separate review and revocation of live access. It takes screenshots under `frontend/test-results` (not versioned); no provider calls, credentials or deployment. A real pilot must separately evidence the actual agent phases and independent QA.

### What Chrome checks

Before packaging, run `npm --prefix quality ci --ignore-scripts --no-audit --no-fund` and `npm run lint` from `frontend` to check the console, reader and scripts with the pinned version of Oxlint. The auxiliary lockfile is independent of the application dependencies. The hosted Chrome job runs axe-core inside the test browser on five historical screens and eight console states. Wait for the exact job to pass before treating them as verified. A rule violation fails the job. Incomplete rules are kept in `evidence.json` for human review. This sampling cannot establish complete WCAG conformance.

The private sign-in flow checks an unavailable service and keyboard retry, a rejected disposable local login and password clearing. The read-only pilot remains public. The trip through the console uses synthetic accounts. Both files, their independent reports and the browser captures are listed in `SHA256SUMS`.

## Performance at 1,000 tickets

### Review measurements · 29 December 2026

One signed-in browser on loopback TLS, 1,000 synthetic tickets and 20,000 events. Each of twenty iterations reloads Overview, opens a ticket, then confirms one additional local ticket using a separate API client. The browser measures navigation to rendered count, click to inspector title and POST to rendered count via the existing SSE connection. Each observation includes two animation frames. P95 uses the nineteenth sorted sample. A reconnect during the update, an external request or a browser error fails the test.

| Revision and raw samples | CPU family reported by runner | Overview p95 | Inspector p95 | POST to render p95 |
| --- | --- | ---: | ---: | ---: |
| [129ffa1](evidence/scale-129ffa1.json) · reference | EPYC 7763 | 744.2 ms | 98.6 ms | 832.4 ms |
| [f59686c](evidence/scale-f59686c.json) · walkthrough added | Xeon 8370C | 697.2 ms | 98.7 ms | 783.3 ms |
| [8f91122](evidence/scale-8f91122.json) · scoped projection and event handling | EPYC 7763 | 430.7 ms | 98.6 ms | 379.7 ms |

The two EPYC runs observed 313.5 ms less time to Overview (42.1%) and 452.7 ms less from confirmation to paint (54.4%). Inspector p95 was unchanged. All used four exposed vCPUs, Linux x64, Chrome 158.0.8127.88, 1440 × 950 and the 2D reduced-motion view. Hosts were allocated separately. Variation between hosts, including the earlier result below, precludes attributing the entire change to a single patch. This measures a warm, single-user workflow. Concurrent operators, first-ever cold reads, GPU rendering, model latency and remote storage require separate measurements.

[Scoped page reads](../internal/store/stages.go) verify the current ledger bytes and workflow binding before reusing a bounded stage projection. Membership, billing and decisions are always read afresh. [Event cursor checks](../frontend/app/eventCursor.ts) let a burst schedule one snapshot while preserving events that arrive during the read. A stale snapshot cannot unlock a write.

To check methodology, compare `frontend/scripts/scale.mjs` and `internal/console/scale_test.go` across the three revisions. Both files are unchanged. Each JSON record links to its exact job and includes all sixty samples. No model turns, third-party requests or deployments were used.

### Earlier run · 9322b6f

The [hosted Chrome job](https://github.com/obahamondev/Minka/actions/runs/52513329492/job/162464262199) at [`9322b6f`](https://github.com/obahamondev/Minka/commit/9322b6fbdbe49e98fdf4ce56c64d45f26e790688) passed 31 browser checks and a separate local load test. The [recorded samples](evidence/scale-9322b6f.json) cover a single user, one synthetic project, 1,000 queued tickets and 20,000 ledger events before 20 additional confirmations. The hosted Linux x64 runner exposed four CPUs on an Intel Xeon 6975P-C. Chrome 158.0.8127.88 used a 1440 × 950 viewport, reduced motion and the 2D interface.

| Measured interval | Median | p95 | Required p95 |
| --- | ---: | ---: | ---: |
| Navigation to a live Overview with visible ticket rows and the current count | 430.7 ms | 447.4 ms | < 2,000 ms |
| Ticket click to the matching inspector title | 98.6 ms | 99 ms | < 1,500 ms |
| Start of the confirmation request to the updated ticket count over the existing stream | 571 ms | 586 ms | < 2,000 ms |

The test waits two animation frames after each condition and uses nearest-rank percentiles across 20 samples. Each iteration reloads the Overview, opens a ticket and confirms a new ticket through a separate API request. A reconnect during the live interval fails the sample. A distinct check exercises keyboard paging, a search, filter reset and the last eight tickets on Board page 32. This run recorded zero external requests, page errors or provider turns. These numbers describe that local workload. They do not establish multiuser, cloud, WebGL or provider latency.

To reproduce on a Linux runner with Node 24 and sandboxed Google Chrome on PATH, complete the build above and use a fresh, disposable test directory supplied by Go.

```sh
go test -mod=readonly -count=1 -timeout=4m -run '^TestConsoleScale$' -v ./internal/console -args -minka-scale=browser
```

## Reviewing a specific revision

The inspector and Knowledge show a same-origin link pinned to the workspace, project, ticket, revision and revision digest. A link requires an authenticated session and the same selected project. It cannot switch projects, grant access, request execution or submit a decision. Opening an older link preserves that revision across a reload even when the ticket has a newer head.

For a current writable ticket with no saved design, its creator can use **Knowledge → Submit a manual design**. Load a UTF-8 JSON file or paste a document. Use the exact generated project ID, revision, base SHA, policy and criteria. The [example](../testdata/catalog-design.json) is synthetic and needs its project ID set to the selected project, with the [matching checks and paths](../testdata/catalog-policy.json). Inspect the preview's manifest and spec digests before confirming. A separate authorized reviewer receives the proposal. The operator document is planned evidence and creates no model session. File contents are sent to the current server only when preview is requested. Keep credentials and personal data out of the input.

Download the [private ZIP and check its exact files offline](console.md#private-review-downloads) from Knowledge, the inspector or a design review request.

### Review without dispatch

In Threads, expand an event to see its public source. Open a request from the matching ticket and revision. A creator can turn an answer into an editable draft. Preview it again before sending. Reading, clarifying and discarding a draft start no provider turn.

For an initial or replacement design, a separate owner or administrator opens the four protected views in Approvals and uses **Verify review files**. The browser checks the manifest and localized reader bytes with SHA-256, their scope, URLs and the matching design source. Confirm the exact manifest and record a reason. The API independently checks the subject, revocation, expiry, original submission, policy and all ten files. A missing or stale digest fails closed. A rejection remains possible if the files cannot be verified. Approval records a review, without granting any execution rights.

**Read a decision after a connection loss.** Open Approvals with the same project selected. The list uses a ticket name only when its revision matches the snapshot. Open any recorded request to read its original title. **View thread** opens that exact revision in a separate tab, including after a later change. Compare the two numbered events and timestamps to the thread. The order comes from the project sequence. Two actions can share a clock tick. Expand **People and request identifiers** to compare the subject, requester, responder and UTC deadline. Expired and superseded requests are read only. A user who submitted a change sees why a second person is required. A fresh answer is displayed only if its subject, revision, action, responder relationship and any required design digest match the recorded request.

The browser check deliberately discards the response to one successful approval. It counts the writes, reads the existing decision again and checks that the reviewer can inspect its original reason and return to the row with Escape on a narrow screen. This exercises the local console on synthetic data. Portable pilot records have a separate operator contract. The console cannot reopen CAT-18.

The read-only request detail includes `history.title`, `history.revision_digest`, `history.requested` and, for a recorded decision, `history.decided`. Both timestamps come from `occurred` on the corresponding scoped event. The handler checks the actor, subject, revision, event order and deadline in the same read transaction as the ticket. A duplicate or inconsistent event fails the read. The inbox index contains no title or event contents. This links two views of the same ledger. It does not independently attest the ledger, sign an answer or renew a review.

### Compare a replacement

In Knowledge, a ticket creator with edit rights can draft a change for the current package. Preview the intended scope before supplying a replacement. For local tickets, **Copy current design and apply proposed criteria** reads and hashes the authorized manifest and architecture source. The copy keeps the previous checks and task bindings for inspection. The editor can prefill a one-to-one change in acceptance criteria. When adding or removing criteria, supply the full revised design to avoid guessing new mappings.

Review the functional, technical, component, connection and ER differences and the affected checks. A read or edit cannot mutate the approved package. Proposing a replacement and approving its manifest require separate actions. The prior reader stays bound to its revision.

## Implemented vs remaining

| Area | Actual UI behavior | Remaining backend boundary |
| --- | --- | --- |
| Login & scope | Local account, optional identity linking, scope selection, owner-managed membership, session renewal/logout | Live OAuth and OIDC checks require operator registration and user consent |
| Overview & Board | Seven stages, real ticket counts and inspector; progressive WebGL infinity and keyboard-accessible stage buttons; 2D fallback | Phase projections require actual worker integration; base API declares intake-only and worker not authorized |
| Tickets | Server preview, persisted draft recovery, bounded tracker sync, explicit issue delivery and read reconciliation | External scopes require a matching private binding. Provider checks use synthetic HTTP until a test grant is authorized |
| Threads & monitoring | Revision-bound public messages, inline clarification, signed-in timeline filters, usage provenance, evidence links and administrator export | Private transcripts and tool arguments stay hidden. Missing charge evidence stays unknown |
| Knowledge | Protected four-part reader, exact manifest links, per-revision history and [verified replacement comparison](evidence/README.md#3-review-a-change) | Manual previews and portable observations retain separate provenance. A review never grants worker access |
| Governance | Creator-only drag and keyboard impact review, independent inbox decision and optimistic revision checks | A blocked move stays blocked. Approval cannot skip an engine prerequisite or create an agent permit |

### Review an existing tracker issue

Use **Settings → Tracker sync** with a verified read binding to pull a page. Choose **Import issue** for an unlinked open item on the current page. Fill in the local scope, preview and confirm. Only the source reference and reviewed local draft enter the ticket. An existing linked issue opens its inspector. If its source changes, the creator can use **Guidance** to compare and propose a local replacement. **Inbox** shows the before and after versions for an independent reviewer. A changed observation or a stale snapshot requires another review. This path cannot write to the tracker or start a worker. See the [read and review contract](specs/trackers.md#reviewing-an-inbound-edit).

## Reviewing project limits

Owners and admins can open **Settings → Edit policy → Simulate policy** to inspect a change. Compare the proposed values with the current limits and affected tickets. Editing an input dismisses the preview. Changing policy leaves earlier tickets on their original version in read-only mode.

For a sensitive change, give a reason and confirm the impact. A second administrator reviews the request under **Approvals**. The original author can withdraw it. The **Guardrails** history lists immutable versions and the number of tickets pinned to each. **Use as a draft** copies an old configuration for a new simulation. It never rewrites history. See [the policy API](console.md#changing-a-pinned-project-policy) for expiry, stale requests and limits.

## Native build boundary

Build on the target Linux or macOS host with a C toolchain for SQLite. On macOS use the Xcode Command Line Tools. Compiling with CGO disabled can check symbol resolution but cannot establish a functioning database. Inspect `minka version`, `/readyz` and `/api/v1/capabilities` after starting the binary. Only a frontend build embedded before Go compilation can set `ui=true`. A private CLI smoke check on a clean checkout is available with `go run ci/check-console.go -require-ui -operator ./bin/minka`.

The strict `minka doctor` and `minka codex` worker path requires Linux. On native macOS those subcommands stop before reading profiles or entering a worker. The [portable pilot](pilot-execution.md) uses a separate binary, an approved scope and a distinct evidence format. Building either executable never grants permission to start a model turn.

## Navigation and contrast checks

Use **Tab** to reach **Skip to content** and **Enter** to move focus to the current view heading. At narrow widths the sidebar keeps its accessible names and pending review count. The Chrome check exercises both languages, both themes and 390, 720, 1024 and 1440 CSS pixel layouts. The 720 px layout checks reflow at half the desktop width. It cannot establish actual browser zoom behavior or screen reader compatibility. A separate test computes contrast for foreground colors and input boundaries against the main surfaces.

## Private native install on macOS

Use a clean Git checkout at a reviewed commit. Install the Xcode Command Line Tools, a native Go toolchain (CI uses Go 1.26.12) and Node 24. The first three commands download locked dependencies. The packaging step uses those caches offline. Run from the repository root in Bash.

```sh
set -euo pipefail
umask 077
export GOTOOLCHAIN=local GOWORK=off
go mod download
go mod verify
(cd frontend && npm ci --ignore-scripts --no-audit --no-fund)
bash ci/package-operator.sh
cd "bin/Minka-darwin-$(go env GOHOSTARCH)-$(git rev-parse --short=12 HEAD)"
shasum -a 256 -c SHA256SUMS
cat evidence/console.json
```

The command builds a private folder named after the architecture and the first 12 commit characters. It refuses to replace an existing directory. The app runs from the folder without a Node or Go runtime. Check `evidence/version.json` for the exact commit. The self-test uses a disposable account and an ephemeral HTTPS port. A successful receipt requires a real login, one synthetic local ticket, ten file checks, SSE recovery and HTTP 401 responses for a second client retaining the previous session after rotation and after logout. A renewed client must still be able to download the exact original archive. No browser settings, trust stores, CLI profiles or other applications change. The native workflow tests the same steps on a standard macOS runner. It does not publish an unsigned executable, run a worker or open a model session.

The packager verifies the Go notice before writing it. It checks `GOROOT/LICENSE` first. Only on macOS, if that file is absent and the physical root is a Homebrew Go keg's `libexec`, it checks the same keg's `LICENSE`. Both layouts require the reviewed Go license bytes. Run `bash ci/test-go-license.sh` from the repository root to check this rule without building a package.

**Local observation · 29 December 2026.** On an M2 Mac with Homebrew Go 1.27.4, [374f0e3](https://github.com/obahamondev/Minka/commit/374f0e3073febbb4f4569bbc97d3186845824b19) stopped at the original notice lookup. The operator completed the remaining steps manually using the same keg's license. All 25 checksums matched. The native loopback TLS check verified seven phases, ten files, SSE resume and session revocation with zero model turns. The [hosted ARM64 job](https://github.com/obahamondev/Minka/actions/runs/52594964993/job/162745836502) was cancelled before any step ran due to runner capacity. This observation covers the earlier build and manual completion only.

Read `LEEME.md` in the verified folder for persistent account setup. Use `./bin/minka serve` with an operator-trusted certificate and matching key for the browser. For command-line inspection, the local test certificate can be pinned as described in [the console runbook](console.md). Keep normal TLS verification and Gatekeeper enabled. The optional `-open-browser` flag opens only the local origin.
