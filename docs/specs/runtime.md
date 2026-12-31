# Codex worker boundary

## Two-turn local pilot

[The provider graph](../../workflows/codex-pilot.yaml) accepts one bounded HTTP ticket, checks its eligibility, and reserves at most one turn for the architect and one for the developer. Triage and QA planning are deterministic for this constrained pilot. The example budget caps observed tokens at 30,000 and cloud spend at zero. Token observations are asynchronous. They cannot guarantee a provider-side hard limit or establish the remaining subscription balance.

1. [Connect](../../internal/codexpilot/pilot.go) requires an approved authority, current ticket reader, policy and independent checker. It runs the OS probe before admitting the work. The account is a scoped alias. The controller receives no credential bytes.
2. The architect sees only normalized intake and routing evidence. The output schema covers the design, bounded budget, observable HTTP cases and task. The controller rejects changed expected responses, unauthorized paths and scope changes.
3. A manual decision covers the exact wait subject, including the run, policy, input and expiry. A changed ticket or unauthorized actor cannot start development. Waiting releases worker capacity.
4. The developer starts a fresh thread and receives the approved specification artifacts. The writable checkout contains only the initial Go module. The controller inspects the stopped checkout and accepts only a change to `main.go`. A new private Git repository records the candidate, diff and file hashes. A model cannot provide the commit identity.
5. An independently authorized [checker](../../internal/workspace/checks.go) receives read-only copies of the source and controller-owned tests. Build and test use separate offline namespaces, fixed arguments, limited output and timeouts. The checker binds receipts to the candidate SHA. The model cannot claim a passing check. Only successful independent checks can produce `pilot_verified`. This graph has no path to merge, publish, staging or production.

The controller is a Go integration point. The CLI includes a [Linux supervisor client and server contract](worker.md) for admission, human decisions, scoped sessions, sealing the checkout and independently authorizing `workspace.Checker`. Check the approved account, exact project and current revision. Require explicit model and usage approval. Confirm the operator identity and decision digest outside model input. Attest the worker image, trusted Go toolchain and OS resource limits. For the checker, supply an immutable, credential-free root filesystem with `/usr/bin/prlimit` and `/usr/local/go/bin/go`. An unverified worker must be refused. The CLI offers graph validation, independent readiness diagnostics and explicit supervisor-backed commands. It has no switch that converts a host login into a live model grant.

## Protocol and isolation

The [App Server wire guide](https://developers.openai.com/codex/app-server) defines the handshake and thread/turn messages. The [preflight checks](../../internal/agent/preflight.go) test the account type, exact model, reasoning effort and included usage independently of the OS namespace test. They use `account/read` with `refreshToken` false, `model/list` and `account/rateLimits/read`. A missing included-usage indicator blocks an actual turn. Before sending a prompt, Minka requires the server to confirm the expected model, working directory, approval mode and sandbox type with networking disabled. Unknown or broader effective policies stop the session. Minka correlates requests and terminal thread/turn identifiers, checks final JSON against the role contract and records session checkpoints. An unavailable usage count remains unknown. The final checkpoint records elapsed time, cumulative input, output, cache and reasoning counters when supplied, observed rate percentages and tool event counts. Raw command arguments and provider messages are excluded. Repeated usage snapshots count once. Unknown events and rate notifications do not reset the progress timer. The absolute deadline also applies during continuous output.

### At-least-once tool notifications

The [App Server item lifecycle](https://developers.openai.com/codex/app-server/) supplies an item ID with starts and completions. The normal worker meter counts each tool start and result once within a validated thread and turn. A result records a terminal notification, which may be a decline or failure. Repeated deliveries with the same JSON content do not renew idle time, notify observers twice or add another tool. The in-memory meter keeps the type and digests for up to 2,048 tool IDs per turn. Conflicting content, a tool without an ID, a completion without its matching start or exhaustion of that bound interrupts the turn. No command or response body enters the checkpoint. After any interruption the existing attempt and receipt rules still apply. The portable path continues to deny tool activity before metering. The meter never grants access or reissues a tool.

A role may resume only its own attempt with the same input, policy, model, workspace and account scope. An uncertain started turn is held for inspection. No cross-role history is copied.

The Linux launcher requires a dedicated immutable root filesystem, pinned Codex executable, private checkout, explicit authorization callback and a working user/network namespace probe. The bundled launcher is offline and has no host credential mounts. It cannot supply a live model connection. A separately reviewed model access boundary is required for live sessions. Do not mount a personal credential directory, use an unapproved connection or relax namespace policy to make a test pass.

## Independent QA and rework

For preview or production, pin the independent runner digest in the agent policy. The [QA executor](../../internal/engine/quality.go) accepts one result per required check for the exact candidate and approved plan. It verifies the runner's request identity, command and log digests, exit status, case results and observed duration. A missing or skipped check blocks progression. The runner must obtain the actual tree and execute only protected commands in its own sandbox. Coverage remains absent unless measured.

On an assertion failure or requested review changes, [the developer input](../../internal/engine/feedback.go) is rebuilt from the prior immutable candidate, checks and findings. Only the failed criteria or reviewed file locations and details cross that boundary. The previous session, raw test logs and provider tool calls stay private. A new SHA with an unchanged patch fails validation. A change of specification, budget, delivery target or build profile requires a new pinned run. The bounded two-turn pilot stops on failure and has no repair budget.

## Verification status

`TestTwoRoleProtocol` uses a scripted JSON-lines peer over an in-memory pipe. It exercises the actual controller, SQLite checkpoints, immutable artifacts, separate scopes, a manual decision and a real Git snapshot. The test deliberately supplies no independent worker and requires the run to block before executing candidate code. `TestSpecCannotWeakenChecks` rejects an altered expected response. Neither test calls a model. No live model or sandboxed candidate execution is claimed.

The hosted [container containment check](../../ci/check-sandbox.sh) uses reviewed, static probe code without model credentials. It runs a separate offline compiler and test container and checks process restrictions, host isolation, the absence of an external network interface and resource limits. It validates that CI environment only. The unprivileged namespace probe on the development controller was denied. No live model authorization has been verified.

The separate `demo` command runs only controller-generated Go templates with fixed inputs and arguments. Its real compilation and test results belong to the template. A Git checkout separates files but provides no OS isolation.

## Optional guidance and summaries

Scope guidance accepts a bounded structured request and returns a question, clarification or proposed change. Timeline summaries consume typed, sanitized evidence only. Both roles have zero approval, write, deployment and shell capabilities. A budgeted model is optional, never on the critical path. Key summaries by workspace, project, ticket, revision, sequence and source digest. Cite visible event IDs and retain a deterministic fallback. Numeric usage, costs and ETA come only from measurements with provenance.

A material instruction waits for the matching approval. Record actor, policy, revision, criteria delta, restart node, affected dependents, cost and risk. An answer to a blocked request is scoped, versioned, expiring and idempotent. It cannot open an unbounded session. Agent commit messages use validated ticket, stage and revision identifiers only.

## Architect output: user design review bundle

For the Spec role, the [design-artifacts contract](design-artifacts.md) extends the existing schema with a versioned architecture graph, summarized data entities/relations, functional overview and immutable artifact manifest, all bound to the technical spec revision. Prefer a single bounded structured output and deterministic rendering. The controller validates identifiers, references, scope, manifest and review subject before Development. No new separate live agent role is required for rendering. Scope Guardian and summarizer may read scoped structured outputs/events but cannot alter approved spec/manifest or admit work. A changed package invalidates affected approval/checks and enters governed change management. Synthetic compiler/renderer verification is not model inference.

## Release acceptance revision 03
[R1](production-readiness.md#r1--real-ticket-agent-runtime-and-evidence) now governs delivery: real Astra SPEC and Development turns, immutable review manifest, independent CI and QA bound to the same candidate. Preserve native sandbox and Linux/portable distinction; fixture tests are not sufficient.
