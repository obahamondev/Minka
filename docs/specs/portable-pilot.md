# PILOT-42 on macOS · experimental contract

This path is an explicit choice. The Linux supervisor, its readiness checks and its `supervisor-and-controller.v1` receipts remain mandatory for the strict worker. A `minka.macos-structured-actions.v1` result is a local observation under the operator's control. It grants no Linux readiness, deployment, spend or production authority.

## Check the installation without sending a ticket

Use the official Codex CLI installed with ChatGPT and an operator-approved ChatGPT login. The CLI owns sign-in. This command never initiates login and never needs provider keys. Keep the official profile private. Do not copy any credential or session file. The default executable is `/Applications/ChatGPT.app/Contents/Resources/codex-cli/CodexCLI.app/Contents/MacOS/codex`. Minka verifies the signed Mach-O executable with Apple’s trust anchor and OpenAI’s signing team `2DC432GLL2`. It does not run the shell launcher. An alternative signed CLI requires both `-codex` and a separately reviewed `-codex-sha256 sha256:…`. An optional `-profile` selects the canonical directory of an already approved CLI profile. The worker drops inherited profile overrides. If `ambient_profile_ignored` is true, compare the approved profile selection with the official CLI before considering a new sign-in. Paths and credentials stay private.

From the experimental branch on macOS with Go 1.26 or newer, set `MODEL` to the exact approved model identifier. Then run

```sh
go build -mod=readonly -trimpath -buildvcs=false -o ./bin/minka-portable ./cmd/minka-portable
./bin/minka-portable preflight -model "$MODEL"
```

If the model ID is unknown, use `./bin/minka-portable catalog` after building. It checks the canaries, official account, included allowance and catalog of visible OpenAI models offering low effort. Its successful stage is `catalog-only`. It opens no thread, selects no model and cannot be used as an admission or a receipt. Use only an explicitly approved ID on the subsequent request. Each failed check reports the exact protocol method or local stage without returning the server's response.

The preflight uses a temporary, synthetic checkout with a readable scope marker. The official sandbox must deny reading a synthetic sibling and writing inside the checkout. Neither canary contains a secret. A managed requirement, failed signature check, unsupported protocol field or missing profile blocks progress. No command disables an OS protection.

The client requests a restricted, named read-only permission profile, with network disabled for tools. It opts into the official beta protocol for named profiles and empty environment lists. It checks ChatGPT account type, stable identity binding, model and low effort, explicit `ordinaryUsageAllowed=true`, usage windows, profile availability, absent MCP registrations and effective restrictions in a new ephemeral thread. A model mismatch can return allowed catalog IDs for local selection. A missing allowance blocks admission even with unused quota. No turn starts on preflight. No token, prompt, raw server message, personal path or account identifier is included in the report.

Success is `checked-without-turn`. This verifies the channel for a subsequent decision. Inference still requires its own approval and a fresh check. Report the failing `stage` and redacted flags only. Avoid sending CLI logs, full configuration or private identifiers.

## Proving an empty MCP inventory

An unscoped `mcpServerStatus/list` reads the global server catalog. A CLI overlay such as `mcp_servers={}` is merged with other tables and cannot prove absence. Minka uses the official [isolated dynamic tools](https://github.com/openai/codex/blob/rust-v0.180.0-alpha.5.1/codex-rs/app-server/README.md#isolated-dynamic-tools-experimental) contract for a fresh ephemeral thread. The [thread manager](https://github.com/openai/codex/blob/rust-v0.180.0-alpha.5.1/codex-rs/core/src/thread_manager.rs) applies explicit isolation, and the [MCP manager](https://github.com/openai/codex/blob/rust-v0.180.0-alpha.5.1/codex-rs/core/src/mcp.rs) supplies an empty catalog for that thread.

1. Check managed requirements and the allowed named profile. Do not change user or managed settings. MCP OAuth storage is disabled only for the pilot process. The approved ChatGPT login stays under CLI control.
2. Request `isolatedDynamicTools=true`, explicit base and developer instructions, no dynamic tools, no environments and no capability roots. The empty thread receives no ticket. Require explicit confirmation from the server, the exact model, a verified checkout with zero runtime roots, no inherited instructions, user review and read-only sandbox with tool networking off.
3. Query `mcpServerStatus/list` with this exact `threadId` and no server or connector filter. Require an explicit empty `data` array with no next cursor. Only then set `no_mcp=true` and admit a pending turn. Recheck independently for every fresh session, including Development.

Share only `stage`, `blocked_reason`, `isolated_dynamic_tools`, `mcp_inventory`, `no_mcp` and `restricted_thread`. The value `registered` confirms at least one registration inside the thread. `rpc_error` means the request failed. An unavailable, interrupted, malformed or incomplete inventory is a block. Never remove plugins, change managed requirements or send server names, endpoints or OAuth data. If the server rejects isolation or required managed hooks are unavailable, stop before sending a ticket.

### Checkout identity and runtime roots

The [thread response](https://github.com/openai/codex/blob/rust-v0.180.0-alpha.5.1/codex-rs/app-server/src/request_processors/thread_processor.rs#L1942) reports the working directory separately from [effective roots](https://github.com/openai/codex/blob/rust-v0.180.0-alpha.5.1/codex-rs/core/src/session/session.rs#L297). The [environment selector](https://github.com/openai/codex/blob/rust-v0.180.0-alpha.5.1/codex-rs/core/src/environment_selection.rs#L1160) returns an empty list without a sole selection. The pilot requests `environments=[]` and `runtimeWorkspaceRoots=[]` and requires an explicit empty root list alongside `isolatedDynamicTools=true` and an ephemeral thread. Missing, null or nonempty roots block admission. Empty roots alone do not establish isolation.

Minka holds an open descriptor to the original private checkout before running the sandbox canaries. Both `cwd` and `thread.cwd` must identify that directory before and after the MCP inventory check. A standard macOS alias under `/var` or `/tmp` requires matching canonical paths and OS file identity. A replaced directory at the same path is rejected. Share only `cwd_identity`, `thread_cwd_identity`, `ephemeral_thread` and `runtime_roots` alongside the other redacted flags. `exact` and `system_alias` each mean identity was verified. Directory names and inode values remain private.

## Account routing and safe diagnostics

The [App Server contract for the bundled CLI](https://github.com/openai/codex/blob/rust-v0.180.0-alpha.5.1/codex-rs/app-server/README.md#selected-workspace-routing) distinguishes initial routing from identity changes. The [wire types](https://github.com/openai/codex/blob/rust-v0.180.0-alpha.5.1/codex-rs/app-server-protocol/src/protocol/v2/account.rs) define the optional account and workspace fields. Login status alone cannot verify App Server access or included usage.

During portable admission, only one `account/updated` with `authMode=chatgpt` and `reason=workspaceRoutingReady` can trigger a recheck. Minka reads `configRequirements/read` without parameters, then `account/read` with `refreshToken=false`. It compares the previous user and workspace in memory. Neither the notification nor a success from the CLI grants access. A missing workspace binding after that notification, a changed owner, an incompatible managed policy, any other update or a late notification during a thread blocks the pilot. The strict Linux path continues to reject all such notifications.

| Redacted result | Operator action |
| --- | --- |
| `workspace_routing_ready` and `routing_rechecked` | The initial notification was observed and reconciled. Require the remaining checks independently. |
| `signed_out` | Confirm the signed executable's `login status` under the same approved default or explicitly selected profile. If that profile is signed out, only the operator can complete official interactive ChatGPT sign-in. Never transfer credentials. |
| `account_changed`, `identity_changed` or `usage_owner_mismatch` | Stop and resolve the account and workspace selection with the operator. |
| `managed_policy` | Have the authorized administrator verify the permitted local profile. Do not bypass policy. |
| `account_routing_error` | The bundled [account processor](https://github.com/openai/codex/blob/rust-v0.180.0-alpha.5.1/codex-rs/app-server/src/request_processors/account_processor/workspace_routing.rs) uses an internal error for routing discovery failures. Confirm the managed workspace and service availability. The label is a diagnostic hint. |
| `account_request_rejected` or `account_rpc_incompatible` | Verify the selected account and supported protocol with the operator. The server did not grant access. |
| `server_error` at `account/read` | Account or workspace discovery failed. Check the official client and managed workspace status. A fresh login is not established as necessary. |
| `allowance_unknown` or `allowance_denied` | Stop. Require an explicit positive included-usage response and valid usage windows before any turn. No paid fallback. |

Only share stages, fixed reason labels and boolean results. Do not send raw RPC output, account data, private profile paths or credentials.

## Inspector data without the web console

`catalog`, `preflight` and `receipt` accept `-summary en` or `-summary es` to return the redacted `minka.portable.observation.v1` view instead of the usual output. The selected command still performs its normal checks. Use `catalog` without this option to list model IDs. Never rerun a model turn to refresh a view.

After preparing a ticket, use this local query at any point, including before SPEC and during review.

```sh
./bin/minka-portable status -state "$STATE" -request "$REQUEST" -summary es
```

The query validates the pinned journal. It performs no network I/O and cannot start, approve or recover a turn. A pending claim yields `reconcile`. The prior confirmed token count remains visible if Development is unresolved. A local journal can report recorded turns and the decision deadline. It cannot grant CI success. Only `receipt -summary en` with the exact SHA, run, attempt and request can produce a verified GitHub view. Deployment remains outside this pilot.

Consumers should branch on stable IDs and states. `not_checked` and `not_observed` indicate absent evidence. `unknown` requires reconciliation. `recorded` describes local operator evidence. `verified` applies only to the named check. Unmeasured token and USD values remain null. The projection is never an authorization input. These CLI views do not enable the web application.

## Pilot boundaries

- One synthetic `PILOT-42` revision, two independent ephemeral App Server sessions, one turn each. The trusted CLI transports model requests. The checkout contains no repository, login, controller, host tools or test source. Both model responses are structured data with no attached execution environment. There is no terminal access for the model.
- SPEC returns the functional and technical content for one stateless Go service. The controller binds the existing HTTP contract, generates the four-view review package and requires an explicit, expiring review of its manifest before Development.
- Development returns Go source as JSON. The controller admits only `main.go` after syntax and policy checks. A human reviews it before publication. The Mac never compiles or runs generated code.
- Independent GitHub Actions build and QA jobs must check the same candidate commit against the pinned parent and original contract tests. Keep generated code inside a networkless, read-only sandbox. No registry, deployment or paid runner.
- A successful portable receipt requires both measured turns, distinct thread and turn IDs, the approved manifest, the exact source hash and independent CI evidence. A handshake, a test peer, a fixture or an ordinary development workflow never completes this pilot.

## Protocol references

[OpenAI agent harness](https://developers.openai.com/blog/codex-as-a-platform) · [App Server](https://learn.chatgpt.com/docs/app-server) · [macOS Seatbelt](https://learn.chatgpt.com/pt-BR/docs/sandboxing) · [beta permission profiles](https://learn.chatgpt.com/docs/permissions) · [Linux worker](worker.md)

The permission profile governs local commands. The application also disables tool environments and checks approval requests, MCP inventory and unexpected action events separately. This is a deliberately smaller assurance boundary than the independent Linux supervisor.

## Run one approved ticket

Use a fresh checkout of this exact experimental commit. Run commands from the repository root. Keep private state outside the checkout. `prepare` performs the same non-turn check as `preflight` and binds its result to a one-time local request. Neither command calls a model. Use the verified executable and the same profile throughout. Add the same optional CLI flags when invoking any model-facing command.

```sh
umask 077
P=./bin/minka-portable
BASE="$(git rev-parse HEAD)"
STATE="$(mktemp -d)/pilot"
"$P" prepare -model "$MODEL" -state "$STATE" -base "$BASE"
```

Review the returned `Request`, the exact parent SHA and `testdata/model-pilot.json`. The only accepted input is the original synthetic ticket. The limit is two observed turns, one per role, at most 30,000 reported tokens combined, 30 minutes from the first claim and zero cloud spend. Usage events can arrive after consumption, so the meter is a stop rule. Only proceed with included use authorized at the provider. No fallback to a paid API key is available.

Set `REQUEST` to the accepted digest. The next command starts the real SPEC turn.

```sh
"$P" spec -state "$STATE" -request "$REQUEST"
```

Open `$STATE/review/review.html` or `review.es.html` locally. Read all four views and the proposed scope. Check the SHA-256 of `review-manifest.json` against `Manifest`. The model authors a constrained narrative. Go owns the topology of this single stateless endpoint, locked criteria, policy, tests and rendering. Verify that all prose agrees with those limits. A model cannot approve a revision.

Only the authorized local operator may record an actual decision. If rejected, leave the state stopped. If approved, set `SUBJECT` and `MANIFEST` to those exact reviewed values and `DECISION` to the real review identifier. Finish the independent implementation turn before approval expiry. The shorter of 15 minutes and the remaining ticket budget applies.

```sh
"$P" approve -state "$STATE" -request "$REQUEST" -accept "$SUBJECT" -manifest "$MANIFEST" -decision "$DECISION"
"$P" implement -state "$STATE" -request "$REQUEST"
"$P" inspect -state "$STATE" -request "$REQUEST"
```

Each turn starts a dedicated official process with a fresh ephemeral thread. It binds the same CLI digest, salted account identity, model and allowed profile. Minka accepts a typed answer, checks the Go source shape and writes a formatted candidate under `$STATE/main.go`. The compiler, tests and runtime remain off the Mac. Inspect the source as plain text. Verify its SHA-256 against `Candidate` and review the diff for scope, safety and sensitive data.

A repeated successful step only rechecks saved bytes. A durable claim without a complete answer returns an unknown outcome. Reconcile that turn and quota manually. Never delete a claim or automatically start a new ticket. Local operator custody is trusted. Session and turn references are hashed, and reported token totals are actual observed counters. USD remains unknown. The portable record is neither signed by OpenAI nor attested by the Linux supervisor.

## Independent Actions evidence

After source review, create a fresh branch matching `experimental/pilot-42-*` at `BASE`. Add only `pilots/PILOT-42/main.go` using the reviewed candidate. Commit the single file with one parent and publish only that branch to the authorized public repository. Never publish the state directory. Do not run the generated program locally. The workflow runs two independent jobs on standard GitHub-hosted runners for this public project. Both jobs check the SHA and single-file diff. Each constructs its own scratch image from pinned Go and a minimal source set. Only QA receives the immutable tests. No credential, runtime host mount or network is available to candidate code.

When both checks finish, set `SHA`, `RUN` and `ATTEMPT` to the actual candidate commit, Actions run ID and attempt number.

```sh
"$P" receipt -state "$STATE" -request "$REQUEST" -sha "$SHA" -run "$RUN" -attempt "$ATTEMPT"
```

The verifier queries public GitHub with no token. It checks the workflow, branch, event, parent, source, immutable test and module files, CI script, Dockerfile, job IDs, step outcomes and attempt. It writes `portable-RUN-ATTEMPT.json` only on success. API rate limits, a missing public ref or incomplete jobs leave the receipt pending. A local protocol test and a Mac cross-build do not establish live inference. The Linux worker and its independent receipt remain unchanged.
