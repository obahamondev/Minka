# Codex worker boundary

## Two-turn local pilot

[The provider graph](../../workflows/codex-pilot.yaml) accepts one bounded HTTP ticket, checks its eligibility, and reserves at most one turn for the architect and one for the developer. Triage and QA planning are deterministic for this constrained pilot. The example budget caps observed tokens at 30,000 and cloud spend at zero. Token observations are asynchronous. They cannot guarantee a provider-side hard limit or establish the remaining subscription balance.

1. [Connect](../../internal/codexpilot/pilot.go) requires an approved authority, current ticket reader, policy and independent checker. It runs the OS probe before admitting the work. The account is a scoped alias. The controller receives no credential bytes.
2. The architect sees only normalized intake and routing evidence. The output schema covers the design, bounded budget, observable HTTP cases and task. The controller rejects changed expected responses, unauthorized paths and scope changes.
3. A manual decision covers the exact wait subject, including the run, policy, input and expiry. A changed ticket or unauthorized actor cannot start development. Waiting releases worker capacity.
4. The developer starts a fresh thread and receives the approved specification artifacts. The writable checkout contains only the initial Go module. The controller inspects the stopped checkout and accepts only a change to `main.go`. A new private Git repository records the candidate, diff and file hashes. A model cannot provide the commit identity.
5. An independently authorized [checker](../../internal/workspace/checks.go) receives read-only copies of the source and controller-owned tests. Build and test use separate offline namespaces, fixed arguments, limited output and timeouts. The checker binds receipts to the candidate SHA. The model cannot claim a passing check. Only successful independent checks can produce `pilot_verified`. This graph has no path to merge, publish, staging or production.

The controller is a Go integration point. The CLI includes a [Linux supervisor client](worker.md) for admission, human decisions, scoped sessions, sealing the checkout and independently authorizing `workspace.Checker`. Check the approved account, exact project and current revision. Require explicit model and usage approval. Confirm the operator identity and decision digest outside model input. Attest the worker image, trusted Go toolchain and OS resource limits. For the checker, supply an immutable, credential-free root filesystem with `/usr/bin/prlimit` and `/usr/local/go/bin/go`. An unverified worker must be refused. The CLI offers graph validation, independent readiness diagnostics and explicit supervisor-backed commands. It has no switch that converts a host login into a live model grant.

## Protocol and isolation

The [App Server wire guide](https://developers.openai.com/codex/app-server) defines the handshake and thread/turn messages. Before sending a prompt, Minka requires the server to confirm the expected model, working directory, approval mode and sandbox type with networking disabled. Unknown or broader effective policies stop the session. Minka correlates requests and terminal thread/turn identifiers, checks final JSON against the role contract and records session checkpoints. An unavailable usage count remains unknown. The final checkpoint records elapsed time, cumulative input, output, cache and reasoning counters when supplied, observed rate percentages and tool event counts. Raw command arguments and provider messages are excluded. Repeated usage snapshots count once. Unknown events and rate notifications do not reset the progress timer. The absolute deadline also applies during continuous output.

A role may resume only its own attempt with the same input, policy, model, workspace and account scope. An uncertain started turn is held for inspection. No cross-role history is copied.

The Linux launcher requires a dedicated immutable root filesystem, pinned Codex executable, private checkout, explicit authorization callback and a working user/network namespace probe. The bundled launcher is offline and has no host credential mounts. It cannot supply a live model connection. A separately reviewed model access boundary is required for live sessions. Do not mount a personal credential directory, use an unapproved connection or relax namespace policy to make a test pass.

## Verification status

`TestTwoRoleProtocol` uses a scripted JSON-lines peer over an in-memory pipe. It exercises the actual controller, SQLite checkpoints, immutable artifacts, separate scopes, a manual decision and a real Git snapshot. The test deliberately supplies no independent worker and requires the run to block before executing candidate code. `TestSpecCannotWeakenChecks` rejects an altered expected response. Neither test calls a model. No live model or sandboxed candidate execution is claimed.

The separate `demo` command runs only controller-generated Go templates with fixed inputs and arguments. Its real compilation and test results belong to the template. A Git checkout separates files but provides no OS isolation.
