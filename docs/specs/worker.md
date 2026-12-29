# Portable Linux worker

Run the controller on a dedicated, pre-authorized Linux worker. Keep the controller state, the operator supervisor, the disposable model checkout and the independent test filesystem separate. The bundled offline Bubblewrap launcher has no connection to a model. A hosting provider must supply a supervisor with authorized Codex access. Minka talks to its private local socket and never reads the user's model login, browser state or provider keys.

## Readiness

```sh
go build -trimpath -o minka ./cmd/minka
./minka doctor -json
./minka doctor -json -worker "$PROFILE"
```

A nonzero exit status indicates a missing requirement. The JSON separates the OS namespace probe, the operating system peer, the model worker's isolation, the model connection, the account authorization and the independent checker. On a machine without a profile only the OS check can run. A successful probe does not send a ticket, execute a turn or prove a live model receipt.

| Requirement | Operator preparation |
| --- | --- |
| OS | Enable a supported unprivileged sandbox on the dedicated worker. Minka probes `/usr/bin/bwrap` with user and network isolation. A denied kernel operation stops execution. Do not relax the controller host or attach a Docker socket. |
| Supervisor | Provision a same-service-UID Unix socket with mode 0600 in a canonical private directory of mode 0700. The controller checks the path and Linux peer identity. Keep the supervisor socket outside the worker checkout and toolchain filesystem. |
| Model | Use an explicitly approved account alias, immutable Codex image digest and model ID. The supervisor must enforce the model allowance, resource limits, fresh process and scoped connectivity. Do not inherit a personal home directory or switch to paid API access. |
| Checkout | Provision a private empty directory, mode 0700. The supervisor maps only the current checkout to `/work`. Only the developer can write there. Never expose the parent directory. |
| Checker | Supply a distinct immutable, credential-free Linux root with executable `/usr/local/go/bin/go` and `/usr/bin/prlimit`. The supervisor must attest the root digest, toolchain version and resource policy before authorizing either fixed operation. Use a separate location from the workspace. |
| Decision | Confirm the signed-in operator, independent grant record, exact digest, actor role, decision and expiry outside the model. The argument `-actor` is a claim to verify and confers no permission. |

An operator-owned JSON profile must be a regular file, mode 0600, outside the checkout. The following values are placeholders. Use absolute canonical paths, replace both digests with verified `sha256:` identities and retain only an alias for the approved account.

```json
{
  "Project": "sample",
  "Socket": "/run/minka-private/authority.sock",
  "WorkDir": "/var/lib/minka-pilot/checkouts",
  "Model": "approved-model",
  "Effort": "medium",
  "Account": "pilot-account",
  "WorkerDigest": "REPLACE_WITH_CODEX_IMAGE_DIGEST",
  "CheckerRoot": "/opt/minka-images/go",
  "CheckerDigest": "REPLACE_WITH_GO_IMAGE_DIGEST",
  "Toolchain": "go1.26.12"
}
```

## Run and approve

Start only after the project and model allowance are approved. Use the same private state directory and unchanged spool file for each command. A profile with a missing supervisor fails before a run is admitted. The pilot supports the bounded HTTP requirement described in the [local example](../demo.es.md).

```sh
STATE=.minka/codex
TICKET=testdata/health.json
./minka codex run -worker "$PROFILE" -ticket "$TICKET" -state "$STATE"
./minka show -state "$STATE" -id "$RUN" -node spec -file spec.md
./minka show -state "$STATE" -id "$RUN" -node spec -file architecture.json
```

Read `RUN` and `SUBJECT` from `run_id` and `wait.Subject`. Obtain the matching decision ID from the operator's approval process. Use `reject` for a denial. A later `run` reads the pinned state and resumes the approved step.

```sh
./minka codex approve -worker "$PROFILE" -ticket "$TICKET" -state "$STATE" \
  -id "$RUN" -subject "$SUBJECT" -actor "$ACTOR" -decision "$DECISION"
./minka codex run -worker "$PROFILE" -ticket "$TICKET" -state "$STATE"
./minka status -state "$STATE" -id "$RUN"
./minka show -state "$STATE" -id "$RUN" -node qa_execute -file qa_results.json
```

## Supervisor protocol v1

[Go wire types](../../internal/worker/supervisor.go) are authoritative. One connection carries one request, framed as a single UTF-8 JSON line of at most 16 KiB. Each request has a fresh nonce. The response is a single line up to 8 KiB within five seconds. Use `Protocol` equal to `minka.supervisor.v1`, `RequestDigest` equal to SHA-256 of the exact request bytes excluding the newline, prefixed with `sha256:`, and `Expires` as a Unix timestamp at most 60 seconds ahead. The digest correlates requests. Socket ownership and the OS peer check establish local identity. The authority must return explicit booleans for `Authorized`, `WorkerIsolated`, `ModelTransport`, `AccountAuthorized` and `CheckerReady`.

| Action | Trusted supervisor responsibility |
| --- | --- |
| `probe` | Report independent capability checks. No model invocation or ticket payload. |
| `admit` | Validate the exact project, ticket digest, policy, account, model, effort, image pins and usage authorization. |
| `decide` | Validate the existing external human decision against all supplied fields. Reject expiry, mismatched delivery and revoked authority. |
| `open` | Validate current run, role, policy, input, lease epoch and scope. Derive the local checkout from the configured private work directory and the workspace digest without its prefix. Start one official `codex app-server` in an isolated worker. After acknowledging, bridge its JSON-lines stream on that socket. Wait for the controller's initialize message first. Disconnect must stop the entire worker before its checkout can be inspected. |
| `seal` | Stop all processes for the exact scope and revoke writes. Acknowledge only after the checkout is quiescent. The controller refuses to inspect a live checkout. |
| `check` | Authorize only the exact current build or test identity, file hashes, epoch and separate toolchain digest. The controller starts the isolated checker. |

The supervisor is a deployment trust dependency. This repository supplies the client, gate checks and offline launcher. A compatible installation and live credentials were unavailable for the reported development run. The development workflow does not receive a worker profile.
