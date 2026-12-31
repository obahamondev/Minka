# Private control API

The service is a Go binary with embedded workflow definitions, SQL migrations and a brand icon. It serves the REST API, scoped event streams and compiler-generated review documents on one HTTPS origin. A [console build](console-ui.md) serves Nuxt at `/` and JSON at `/api/v1/capabilities` and `/readyz`. Source-only binaries report `ui=false` and return capabilities at `/`. The worker, signer, checker and provider authentication are separate.

## Reproduce the local check

Use Linux with Git, Go 1.26.12, a C compiler, SQLite build prerequisites, readelf, jq and Node 24. Start from a clean checkout. The Go smoke program is optional after installation.

```sh
go mod download
go mod verify
(cd frontend && npm ci --ignore-scripts --no-audit --no-fund && npm run build)
bash ci/prepare-operator.sh
go run ci/check-console.go -require-ui -operator ./bin/minka
```

Expect one local queued ticket, seven phases, ten verified files, a resumed SSE stream, HTTP 401 on export after logout and zero provider turns. The [smoke program](../ci/check-console.go) uses a random temporary identity and a new working directory. It validates the server certificate. It does not read account settings or use third-party credentials.

## Persistent local account

From the intended private working directory, run the following in Bash. Use a unique password with at least 12 characters and at most 1,024 bytes. The command rejects passwords on the command line and interactive stdin. A password manager can also pipe the value directly.

```sh
set +x
umask 077
read -rs -p 'New owner password: ' MINKA_INPUT
printf '\n'
printf '%s\n' "$MINKA_INPUT" | ./bin/minka user init -name owner -password-stdin
unset MINKA_INPUT
./bin/minka serve
```

The optional `serve -open-browser` command launches only the bound numeric loopback HTTPS origin in local mode when the bundle is present. It preserves browser trust checks. Hosted mode rejects the flag before opening state.

The first operator action creates one local account. A second `init` is rejected. Each workspace belongs to its creator. Use `user add` with the same private input method to provision additional identities. Provisioning alone grants no workspace or project access. `user revoke -name NAME` revokes all active sessions for that account. It does not remove the account.

The default state directory is `.minka/console`. Specify `-state PRIVATE_DIR` consistently for a different location. Keep it owner-only and off shared filesystems. `console.sqlite` contains identities, hashed session handles, short-lived sign-in challenges, access decisions, drafts, review files and events. Distinct project subdirectories contain the existing versioned workflow ledger. Protect the whole directory. A workflow-only backup excludes the identity and review database. Stop the service and take a consistent private copy of all files before upgrading. A newer or foreign database is rejected.

A local installation creates a private TLS leaf and key for loopback. From a second terminal, pin the certificate explicitly.

```sh
curl --fail --cacert .minka/console/loopback.crt https://127.0.0.1:8443/readyz
```

Do not disable certificate verification or install an unreviewed trust root. The loopback certificate lasts 90 days. For rotation, supply a matching operator-issued chain and private key with `-tls-cert` and `-tls-key` and distribute the new public pin. Hosted mode requires `-mode hosted`, an explicit `-origin https://HOST`, an appropriate `-listen IP:PORT` and a matching operator TLS pair. Configure a private authenticated perimeter and session-aware logging before exposure. No forwarded authorization or wildcard origin is trusted. Never log cookies, authorization codes, CSRF values, request bodies or issuer secrets.

Account verifier format v1 uses Argon2id with 64 MiB, three iterations, two lanes and a random 16-byte salt. Google and Microsoft use OIDC. GitHub user login uses an OAuth App. See [provider configuration](specs/login-providers.md) for explicit registration and subject linking. No login can authorize writing to a tracker. Never supply a Codex profile to these commands.

## Prepare provider access

Use the [offline access check](provider-setup.md) before connecting accounts. It distinguishes login application registration, an exact read reference and optional publication access. The settings panel uses the same metadata checks for the active actor. Remote verification requires separate consent.

## API journey

Prefix all routes with `/api/v1`. Always use HTTPS. POST requests require the exact `Origin` and `application/json`. The session cookie is Secure, HttpOnly, SameSite Strict and host-only. Return the `csrf` value from login or session in `X-CSRF-Token` for authenticated POSTs. Use `Idempotency-Key` with a unique random value per business command. When retrying, keep the key and body bytes identical. A different body under the same key returns 409. The server rechecks membership before replay.

1. `POST /auth/login` accepts `name` and `password`. `GET /session` identifies the user. `POST /auth/renew` rotates the cookie and CSRF value. `POST /auth/logout` removes the session. Both take an empty object. Sessions expire after 30 minutes and cannot be renewed beyond eight hours.
2. `GET /onboarding` reports the next step, current selection and any private draft. `GET /workspaces` lists memberships and their versions. `POST /workspaces` with `name` creates a workspace. Under `/workspaces/{workspace}`, use `POST /select` with `{}` to resume at the project picker after reload. This clears only the caller’s selected project and keeps its drafts. List or create `/projects` with GET or POST. Select an existing project with `POST /projects/{project}/select` and an empty object.
3. The owner replaces a user's grant with `POST /workspaces/{workspace}/members`. Supply `name`, `expected_version`, `role` and an array of `projects`. Editor and viewer require explicit project IDs. Admin applies to every project. Use `remove` and an empty array for revocation. Only the workspace owner can grant rights. An administrator cannot approve their own proposals.
4. Under `/workspaces/{workspace}/projects/{project}`, send `POST /configure` with `expected_version` set to zero and a `config` object. Use the [review flow](#changing-a-pinned-project-policy) to replace a pinned policy. The [typed configuration](../internal/console/config.go) pins the repository, branch, source SHA, model alias, tracker, allowed files and checks, manual gates and budget. Changes append a version. The current service permits zero cloud spend and no production execution. A submitted repository reference remains unverified until bound to independent evidence.
5. `POST /tickets/preview` accepts `expected_version` and `draft` containing `title`, `context`, `requirements` and `criteria`. Send the returned `digest` to `POST /tickets/confirm` within 15 minutes. A repeated confirmation maps to one ticket. With `tracker=local` no external issue is created. For a private external binding, follow the [read checks and explicit GitHub issue confirmation](specs/trackers.md#private-control-api). Missing authority blocks the operation. Read the project `/snapshot` and `/tickets/{ticket}` for current evidence.
6. `GET /events?cursor=CURSOR` streams ordered metadata from the same project. Use `Last-Event-ID` on reconnect. `once=1` returns a bounded page. Reload a snapshot on a gap, HTTP 410 or a reset event. For snapshots with `next_after`, continue with `after` and `at` set to the returned ID and cursor. Revoked or expired readers lose access. Events contain public identifiers and evidence hashes. Token counts, cost and ETA remain unavailable without measurements.
7. `POST /tickets/{ticket}/designs` accepts `origin` set to `manual`, the current `revision`, `revision_digest`, `policy_digest` and the typed `design`. Match the pinned project, `rN` revision, budget, branch base, checks and paths. The requirement is the space-joined ticket requirements. Criteria IDs start at `AC-01` and their expected outcomes must match the confirmed criteria in order. [The smoke example](../ci/check-console.go) supplies all fields. A different package cannot overwrite that revision. The response includes protected reader, manifest and download links. A read rechecks membership, revision, file allowlist and each digest. Treat downloads as confidential copies.
   The Knowledge form preserves the original JSON bytes as `design_json` in place of `design`. Send this to `POST /tickets/{ticket}/designs/preview`. A preview stores an auditable command receipt with no document, decision or inbox entry. Within 15 minutes resubmit the same fields to `POST /tickets/{ticket}/designs` with `accepted=true`, `preview_digest` and `manifest_digest`. The server recompiles and checks both pins against the user, membership version, scope and exact source. The native typed form remains compatible. Both paths create an independent human review request with zero model authority.
8. `POST /tickets/{ticket}/guidance` accepts `revision`, `revision_digest` and a `message` with optional `justification`, `restart_node` and revised `after` criteria. A compatible question can return the current criteria with no state change. Input requests and material proposals appear in `GET /inbox`. Submit `revision`, exact `subject`, `decision`, `reason` and any `answer` to `POST /inbox/{id}/decision`. A requester answers their own input request. For a change or design, a different authorized owner or admin may approve or reject. Approval preserves the prior revision and its evidence. For material changes, review the proposed package and semantic diff before approval. `GET /tickets/{ticket}/revisions` and `?revision=N` retain history.

9. `GET /tickets/{ticket}/governance` supplies current authority and pinned context. Only an authorized creator can `POST /tickets/{ticket}/transitions/preview` with `revision`, `revision_digest`, `message`, `justification` and `transition` containing `from`, `to`, `run_version` and `policy_digest`. A repeat requires `repeat_current=true`. Hard gates withhold the preview digest. To request independent review, submit the same body to `POST /tickets/{ticket}/transitions` with `accepted=true` and the exact `preview_digest`. The ledger stays authoritative. A stale proposal returns 409.
10. Read scoped public event metadata using `GET /timeline`. Admins can `POST /timeline/export` with the exact `through` cursor and sorted `sequences` from the current page. The server rechecks scope and sequence membership. This is a filtered JSON export of evidence identifiers. It excludes private logs, tool arguments and model reasoning.
11. `GET /tracker/bindings` lists available actor grants. Connection checks and `POST /tracker/sync` require explicit consent. Use `GET /tracker/sync` to inspect recorded sync progress. Recover a saved preview via `GET /tickets/preview`. Use the [read-only import path](specs/trackers.md#import-an-existing-issue-using-a-read-grant) to confirm a local draft for an existing issue. Creation and reconciliation have [separate authorization](specs/trackers.md#first-issue-from-the-control-api).

The console admits into an intake-only engine profile. It cannot issue a developer permit, claim the technical gate for an agent, promote a release or deploy. There is no direct stage mutation endpoint. A manual document review records intent only. A real worker must independently observe and authorize the pinned SPEC manifest. See [the operator prerequisites](specs/worker.md#installing-the-linux-supervisor).

## Inspect recorded activity

Follow the ticket's `activity` URL or request `GET /tickets/{ticket}/activity?revision=N`. Membership is rechecked even on a historical URL. The service reads a single workflow ledger snapshot and verifies the expected ticket, project, policy, workflow, version sequence and attempt count. The event sequence here belongs to the run ledger. The project SSE cursor belongs to the control database.

The response reports per-revision events, attempts, manifest digests and whole seconds in measured states. A clock reversal yields an unknown duration. Provider checkpoints are cumulative by thread. Cached input and reasoning output are subcounts. Never add them to the total or sum repeated checkpoints. The `usage` object is ticket-wide across revisions, distinct from the attempt breakdown. Unsettled holds are separate from settled amounts. A missing measurement is null. No price, ETA, transcript, tool argument, private thread identifier or authentication state is inferred from time in the queue.

## Read the decision queue

Use the project snapshot's `cursor` as `at` on `GET …/inbox/index?at=CURSOR`. The result includes active and total counts, server time, next expiry and 25 request summaries per page. Pending requests with an explicit nonempty risk list come first. Within each pending group the earliest deadline comes first. A risk flag is a recorded observation. It carries no inferred severity. Policy reviews remain on the administrator-only policy endpoint.

For another page send the same cursor, the returned `pin` and an `offset` in multiples of 25. A changed project, actor, role or expiry can invalidate the pin. On HTTP 410 reconcile from the current project snapshot. The index includes neither proposal text nor decision rights. Open `GET …/inbox/{id}?at=CURSOR` and match ticket, revision and subject before offering the returned `allowed_decisions`. The server checks the grant and policy again when the actor submits a decision. The legacy `GET …/inbox` route remains available to older clients.

### Private review downloads

Choose **Download design ZIP** from Knowledge, the inspector or a request with a reviewed file binding. The sibling `review.zip` uses the same authenticated, project-scoped reader endpoint and membership checks as the manifest. Proposed files are available only while the matching request remains reviewable. The server records an export audit with the actor, a hash of the scope and manifest, and the archive hash. The browser checks the content type, selected manifest and transport SHA-256 before saving.

Keep the download private. Revoking account access stops subsequent requests and cannot recall a copy that has already left the service. Use an independently trusted manifest digest from the exact revision. Keep the ZIP intact. With `MANIFEST` set to the expected `sha256:…` value and `ARCHIVE` set to the local file, run

```sh
minka verify-design -manifest "$MANIFEST" < "$ARCHIVE"
```

The command reads at most 8 MiB plus a length check. It never unpacks or executes files. It validates the manifest, all ten artifacts, file names, sizes and the canonical ZIP layout. A successful output has `check=archive_integrity_only`, `status=planned` and `execution_authorized=false`. It establishes file integrity only. The decision, CI, runtime and deployment require separate evidence.

## Review a material change

Start with the current ticket revision and its digest. A compatible question returns a read-only explanation. For a change to an existing design, `POST /tickets/{ticket}/guidance` first returns `next=provide_design`, the current manifest hash, the proposed draft, the review gates and affected phases. No approval is open at that point. Supply `proposed_design` with the revised structured answer at `rN+1`, using a new command key. Do not edit individual SVGs or the current approved document.

Review `request.proposal.package`. It contains both reader links, the proposed manifest digest and `diff` for the technical sections, nodes, directed edges, ER stores and user journeys. `diff.impact` follows requirement IDs, task dependencies and shared files to report affected checks and tasks. A shared contract change is conservative. Costs, additional work and technical debt without evidence remain unknown. An unaffected task is not a permit to reuse an output from another execution.

The reviewer must be a different owner or administrator. Approving an initial manual design and approving its replacement both require the exact manifest digest. An absent or different digest returns HTTP 409 and leaves the request open. Rejections and answers omit the digest. To approve the change, include `manifest_digest` from that package alongside the exact subject and **current** ticket revision in the decision. The server recompiles the compared views, verifies the immutable subject and records the reviewed bundle and new revision together. The author's identity and the reviewer's decision remain separate. A rejected, expired, superseded or approved proposal URL stops serving drafts. Open the permanent review links from the accepted revision instead. Loss of editor access supersedes pending requests, even if access is later restored.

When a ticket has no design yet, a draft-only change can precede its first manual design. The reviewed package is still required for development. Manual decisions never launch a model or bypass the independent worker policy.

## Recovery and limits

A confirmation commits a local admission intent. Delivery to the engine uses an immutable normalized item and a deterministic delivery key. A crash between databases may leave a pending row. Before accepting requests, the operator counts the existing backlog and drains it in batches of up to 128. After a committed confirmation, the controller allows up to three seconds to admit up to 16 local intents from that project even if the client disconnects. This step cannot perform tracker writes or start a model. A larger backlog, a timeout or an error leaves a reconciliation notice. Restart the operator to drain outstanding local intents. If `X-Minka-Reconciliation: pending` is present, inspect the ticket and operator state before retrying the same command. The engine's run identity remains stable. The transaction that upgrades the control schema from v1 to v2 adds provider receipts and single-use issue reservations without changing workflow ledgers. Standalone PostgreSQL workflow support does not migrate this SQLite identity directory.

The current control plane is for a private, single-node installation. Identity-provider tests use synthetic signed responses. Automatic hosted tenancy, automatic model execution, unrestricted exports and a production deployment have not been verified.

## Project metering

`GET /api/v1/workspaces/{workspace}/projects/{project}/metrics?at={snapshot_cursor}` requires a current viewer grant, even for a known cursor. Use `after={next_after}` for another page on the same project sequence. A stale cursor returns HTTP 410. Reload the authorized snapshot before making a new request. This read has no model, tracker or deployment side effect.

- A page contains at most 100 current tickets. Each local `usage` is the immutable ticket identity's cumulative meter across revisions. Do not add thread snapshots or historical revision totals to that number. A missing settlement and an explicitly settled zero are distinct. Reservations are separate. Incomplete usage cannot yield a reliable token balance.
- The `measurement` object has the scope of the displayed revision. Queue, wait, blocked and running seconds are controller intervals. They do not represent token usage, processor hours or a bill. A ticket still awaiting admission has no ledger observation. The portable pilot reports its own two turns and observed review wait. Its local policy does not retroactively grant it a budget.
- Only the current revision of a production workflow with both successful production records, the matching verification epoch and a recorded tracker acknowledgement can contribute a delivery. Earlier or later accounting events are excluded. Lead time starts at ticket creation. Cycle time starts at the first running event of this revision. Missing or inconsistent times stay unknown. Portable CI, a staging check, local admission and a fixture are excluded. The current console does not authorize production.

### Recovering an uncertain browser response

If the server committed but the response was lost, inspect the current project first. An explicit retry with identical inputs in the same tab and session reuses the pending command key, including after a reload. A different body, path, actor or session cannot use it. The server checks membership and CSRF before replay, then matches the exact request bytes. The client never sends a retry in the background.

For workspace commands, tab session storage contains only a session-keyed HMAC fingerprint, random idempotency key and expiration. The request body, CSRF value and URLs are excluded. Sign-in, renewal, linking and password inputs use no command journal. Acknowledgement removes the entry and logout clears the journal. With storage unavailable the client retains the key in memory only. Keep that tab open and avoid a reload. After expiry, session renewal or tab loss, inspect the durable ticket, inbox or tracker record before taking any new action. An uncertain external delivery requires read reconciliation.

## Changing a pinned project policy

Owners and admins review the project under **Guardrails**. All requests below are relative to the authenticated project. Send an independent idempotency key for each mutation and reuse it on an uncertain retry with the same body. The first pin uses `expected_version: 0`. Every replacement uses the following sequence.

1. Read `GET /guardrails`. The first page lists the ten newest verified plans, ticket counts, platform limits and up to 25 reviews with open requests first. Use `?before=<next_before>` for older plans. Copying a prior version only fills in a new draft.
2. Send `POST /configure/preview` with `expected_version` and `config`. Compare the changed fields, ticket count and sample, open drafts, connections and unfinished operations. This local simulation records a receipt, performs zero provider requests or model turns and leaves the current policy in place. Resolve pending ticket decisions and unsettled operations first.
3. To confirm, repeat the exact configuration and version at `POST /configure` with `preview_digest`, `accepted: true` and a nonempty `justification`. A change to the member list, affected revisions or active drafts can make an earlier preview stale. The preview expires after 15 minutes. Use the returned expiry for the next step.
4. Only lower numeric limits on an unused policy with no drafts or connections can be pinned immediately. Other changes create an immutable review. A different owner or admin reviews the exact `subject` at `POST /guardrails/{id}/decision` with `expected_version`, `subject`, `reason`, `accepted: true` and `decision` of `approve` or `reject`. Only the requester can `withdraw`. The server re-evaluates the impact in the decision transaction. A successful decision appends a new version only on approval.
5. Reconcile `policy_review_requested`, `policy_review_decided` and `policy_pinned` with the project snapshot. Earlier tickets retain their policy and become read only. Recheck any tracker binding under the new policy. A policy change grants no execution or deployment permission.

The online editor covers project policy. Workspace membership, mandatory platform ceilings, operator worker authorization and revision-level ticket approvals remain distinct controls.
