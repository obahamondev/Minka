# Portable Linux worker

Run the controller on a dedicated, pre-authorized Linux worker. Keep the controller state, the operator supervisor, the disposable model checkout and the independent test filesystem separate. The bundled offline Bubblewrap launcher has no connection to a model. The installation must supply an independent authority, isolated launcher and authorized Codex transport for the Linux supervisor. Minka talks to its private local socket and never reads the user's model login, browser state or provider keys.

## Read-only inventory before installation

Build `go build -buildvcs=true -trimpath -o ./bin/minka-supervisor ./cmd/minka-supervisor` in a clean checkout, placing the binary outside the source tree or in ignored `bin/`. Run as the service UID. These inventory commands never run Bubblewrap, create namespaces or cgroups, start a worker, open the ledger, contact the authority or call a model.

```sh
./bin/minka-supervisor -inspect
./bin/minka-supervisor -inspect -worker "$PROFILE" -operator "$OPERATOR"
```

The first form must fail closed with `operator_not_configured`. The second reads only the existing operator profiles and installation evidence, including the launcher digest and read-only filesystem checks used by installation. Exit 1 indicates a blocker. Exit 0 means the static checks found none. Both forms report `ready_for_admission=false`. Namespace handles and process seccomp describe the observer. They cannot prove that a new sandbox works or that the child is filtered. Preserve the controller SHA and clean-tree bit. Use the live checks below only on an authorized host.

**Dedicated worker proposal.** Reuse an idle, isolated Linux machine only after its owner verifies zero incremental charges. For one concurrent check, reserve a CPU quota of one core, 1 GiB of RAM, no swap and at most 128 processes, plus separate capacity for the supervisor and OS. Start with two vCPUs and 4 GiB on an existing machine and measure peak usage before increasing concurrency. Require a delegated cgroup v2 subtree with CPU, memory, PID and kill controls, working network and user namespaces, immutable launcher and separate checker mounts, protected operator socket and independent grant service. Use a trusted model transport with scoped connectivity. Tools and the checker stay offline. Enforce timeouts, seccomp and kill the entire process tree before sealing.

The approved incremental infrastructure spend is USD 0. A new host would cost billed hours × approved regional hourly rate plus storage, traffic and any model charges. No quote or paid resource is authorized. A standard hosted CI runner may prove a negative admission check. It has no operator profile, model entitlement or customer data and cannot fulfill a ticket. If delegation, grants or egress policy cannot be verified, stop there.

## Readiness

```sh
go build -trimpath -o minka ./cmd/minka
./minka doctor -json
./minka doctor -json -worker "$PROFILE"
./minka doctor -json -worker "$PROFILE" -app
```

A nonzero exit status indicates a missing requirement. The JSON separates the OS namespace probe, the operating system peer, the model worker's isolation, the model connection, the account authorization and the independent checker. On a machine without a profile only the OS check can run. A successful probe does not send a ticket, execute a turn or prove a live model receipt.

With a profile, the basic diagnosis reports the supervisor's attestations. Add `-app` for a dedicated, non-turn connection to the official [Codex App Server](https://developers.openai.com/codex/app-server/). This requires the other checks to pass. It initializes the protocol, reads account type without refreshing tokens, finds the approved OpenAI model and reasoning effort, and requires an explicit positive `ordinaryUsageAllowed` response. Unsupported or missing fields, paid API credentials, exhausted usage and spend controls stop admission. Every live role repeats these checks before its thread. An account alias must already be bound to an approved identity at the supervisor. No command logs in on the operator's behalf.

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
  "Project": "pilot",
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
TICKET=testdata/model-pilot.json
./minka codex prepare -ticket "$TICKET"
REQUEST=sha256:17ea8c0b4a9430527987b9f45de4a691f63fad9edf6fdf8c02f8eac867a53aba
./minka doctor -json -worker "$PROFILE" -app
./minka codex run -worker "$PROFILE" -ticket "$TICKET" -request "$REQUEST" -state "$STATE"
./minka show -state "$STATE" -id "$RUN" -node spec -file spec.md
./minka show -state "$STATE" -id "$RUN" -node spec -file architecture.json
```

Read `RUN` and `SUBJECT` from `run_id` and `wait.Subject`. Obtain the matching decision ID from the operator's approval process. Use `reject` for a denial. For a revision request use `codex request-changes` with the same arguments and `-feedback sha256:...` bound to the external review. The supervisor must check this exact disposition and digest. A later `run` reads the pinned state and resumes the approved step.

```sh
./minka codex approve -worker "$PROFILE" -ticket "$TICKET" -request "$REQUEST" -state "$STATE" \
  -id "$RUN" -subject "$SUBJECT" -actor "$ACTOR" -decision "$DECISION"
./minka codex run -worker "$PROFILE" -ticket "$TICKET" -request "$REQUEST" -state "$STATE"
./minka status -state "$STATE" -id "$RUN"
./minka show -state "$STATE" -id "$RUN" -node qa_execute -file qa_results.json
./minka codex receipt -state "$STATE" -id "$RUN" -request "$REQUEST"
```

Use the example request digest only with the checked-in PILOT-42 input and pilot workflow. For a different ticket, review the new `prepare` output and pin its digest. A revision, criteria, graph, base or expected test change invalidates the pin. Preparation never starts a session. The included pilot permits at most two model turns, 30,000 observed tokens, 30 minutes of total time and zero cloud spend. A provider-side allowance is also required. The spec approval expires after at most 15 minutes.

## Inspect a completed ticket

Use the controller version that ran the ticket. The receipt command rechecks the ledger, attempt manifests, externally confirmed spec grant, two distinct session checkpoints and independently observed supervisor digests, the approved design, candidate file and patch hashes, exact checker commands, binary digest and every HTTP assertion. Both checks must refer to the same Git SHA. An incomplete, unmetered, scripted-only or template run fails. This is an offline consistency check of a trusted installation. It does not carry an OpenAI signature.

Keep raw session identifiers and state private. The receipt contains hashed thread and turn references, model, effort, observed counts, checks and immutable artifact identities. No prompts, raw tool events, account alias, ticket text or source code are included. Review organizational policy before sharing even these digests.

## Supervisor protocol v1

[Go wire types](../../internal/worker/supervisor.go) are authoritative. One connection carries one request, framed as a single UTF-8 JSON line of at most 16 KiB. Each request has a fresh nonce and an `Issued` Unix timestamp. The reference server permits at most 10 seconds of age and two seconds of forward clock skew. The response is a single line up to 8 KiB within five seconds. Use `Protocol` equal to `minka.supervisor.v1`, `RequestDigest` equal to SHA-256 of the exact request bytes excluding the newline, prefixed with `sha256:`, and `Expires` as a Unix timestamp at most 60 seconds ahead. The digest correlates requests. Socket ownership and the OS peer check establish local identity. The authority must return explicit booleans for `Authorized`, `WorkerIsolated`, `ModelTransport`, `AccountAuthorized` and `CheckerReady`.

| Action | Trusted supervisor responsibility |
| --- | --- |
| `probe` | Report independent capability checks. No model invocation or ticket payload. |
| `preflight` | Start a fresh isolated App Server and bridge only the capability methods above. No thread, login, prompt or turn is permitted. |
| `admit` | Validate the exact project, ticket digest, policy, account, model, effort, image pins and usage authorization. |
| `decide` | Validate the existing external human decision against all supplied fields. Reject expiry, mismatched delivery and revoked authority. |
| `open` | Validate current run, role, policy, input, lease epoch and scope. Derive the local checkout from the configured private work directory and the workspace digest without its prefix. Start one official `codex app-server` in an isolated worker. After acknowledging, bridge its JSON-lines stream on that socket. Wait for the controller's initialize message first. Disconnect must stop the entire worker before its checkout can be inspected. |
| `seal` | Stop all processes for the exact scope and revoke writes. Acknowledge only after the checkout is quiescent. Include the observed `Proof` for the exact open scope. The [reference observer](../../supervisor/observation.go) records scoped digests for the App Server, thread, turn and structured answer plus the cumulative token count. A missing observation after a restart is an uncertain outcome. Do not start a replacement turn. The controller refuses to inspect a live checkout. |
| `check` | Authorize only the exact current build or test identity, file hashes, epoch and separate toolchain digest. The controller starts the isolated checker. |

## Embed the Linux supervisor

A dedicated operator can import [the supervisor package](../../supervisor/server.go). It handles the peer UID check, request framing, replay window, profile identity, admission of a single model channel and bounded connection lifetimes. A [protocol filter](../../supervisor/guard.go) limits each channel to the approved methods, strips account identity fields from account reads, enforces the role's sandbox settings and denies a second turn. The preflight connection cannot enter a thread.

```go
func serve(ctx context.Context, profile string, backend supervisor.Backend) error {
    srv, err := supervisor.Listen(profile, backend)
    if err != nil {
        return err
    }
    defer srv.Close()
    return srv.Serve(ctx)
}
```

The included `Operator` implements `Backend` on Linux. An alternative backend must meet the same contract. `Authorize` checks current run, policy, input, epoch, membership, quota, attestation and human decisions against independent records. Its deadline must fit within the remaining lease and three minutes. Make acceptance idempotent across service restarts. `Start` provides an isolated, authenticated App Server stream whose close terminates the owned process tree. `Seal` verifies termination and revocation of writes. Never provide a general shell, raw credential endpoint, host login or unconditional approval callback. The sample tests use synthetic channels only.

The repository contains no installation-specific authority or credential. The hosted development job intentionally receives no worker profile. Its offline checker probe cannot establish access to an authorized agent.

## Control plane separation

The control plane may run without model access. A completed official CLI sign-in supplies no supervisor endpoint, OS isolation, independent checker or model allowance. Keep the operator runtime and credentials out of the portable web binary. A missing authority must block admission before a turn, including after a successful web login.

## Installing the Linux supervisor

Build the private service separately on the worker. Run it as the unprivileged operator that owns the private controller socket and the delegated cgroup. The portable control API does not start it.

```sh
go build -mod=readonly -trimpath -o bin/minka-supervisor ./cmd/minka-supervisor
bin/minka-supervisor -worker "$MINKA_WORKER_PROFILE" -operator "$MINKA_OPERATOR_SETTINGS"
```

Provision the worker profile described above. The second file is a private JSON object owned by the operator, with no group or other access, in a private directory. Do not commit either file.

| Operator setting | Required installation evidence |
| --- | --- |
| `LedgerDir` | Dedicated private directory for the synchronous SQLite ledger. Keep it separate from the project and worker checkouts. |
| `AuthoritySocket` | Private Unix socket with the operator peer identity. The independent authorization service owns its records and signer. |
| `PublicKey` | Base64 Ed25519 verification key for that service. The signing key stays outside the controller, supervisor and project. |
| `Launcher` and `LauncherDigest` | Absolute, canonical path to a root-owned unprivileged ELF on a read-only filesystem and its reviewed `sha256:` digest. |
| `CgroupRoot` | Dedicated cgroup v2 subtree delegated to the operator with CPU, memory, swap and PID control and `cgroup.kill` available. |

The [operator backend](../../supervisor/operator.go) rejects a root process, overlapping paths, writable images, failed namespace isolation and missing checker tools. The checker root needs the pinned Go toolchain at `usr/local/go/bin/go` and `usr/bin/prlimit`. Its mount and image digest require independent attestation. The installation supplies the signer, launcher, immutable root filesystem and containment. A successful compile cannot attest any of them.

### Authority contract

A private peer receives one line of JSON encoding `supervisor.Challenge` with protocol `minka.operator.v1`. The installation hash covers the worker profile, launcher digest and cgroup root. A response is a single JSON line under 8 KiB. Its `Body` is the exact JSON object encoding `supervisor.Grant` and its `Signature` is base64 Ed25519 over the UTF-8 prefix `minka.operator.grant.v1` followed by a single LF byte and the unchanged body bytes. The grant binds the challenge digest, nonce, action, account alias, policy, ticket, run, epoch, input and lease when applicable. Check those against independent records before signing. A human reviewer must authorize the exact SPEC gate subject, which covers the four-view design package. Never sign merely because a request arrived.

The [operator ledger](../../supervisor/ledger.go) records admission, nonce, one reservation per role, the review decision and the ordered build and QA identities. An uncertain launch or termination remains reserved across a restart. Preserve the ledger and investigate under operator control. A timeout is not evidence of quiescence. Avoid deleting state to force retries.

### Site launcher contract

The [launcher boundary](../../supervisor/process.go) starts the pinned descriptor with the single argument `app-server`, an empty environment, stdin/stdout for framed traffic and a bounded `supervisor.Launch` on descriptor 4. Descriptor 5 exists only for a scoped checkout. Its access must be enforced by the trusted launcher. Preflight has no checkout and cannot start a turn. The launcher must separate the authenticated, approved model transport from isolated tools, enforce the supplied deadline and checkout access, and honor process containment. Do not expose a login directory, provider secret, browser session, unrestricted network or worker control socket to tools. The supervisor kills the cgroup and checks `populated 0` before seal. A seal also requires an independently observed completed turn and signed revocation of writer access.

Operator tests use ephemeral test keys and synthetic records. The installation and provider path still require an authorized host. Leave `doctor` blocked if any prerequisite is missing. A signed-in CLI, a clean OS check or a successful handshake alone supplies no inference evidence.
