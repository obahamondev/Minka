# Scoped intake

The CLI provides an optional intake-only endpoint and one-page polling command. It never starts workers for remote tickets. Use one immutable binding ID per provider, project and account scope. Scope changes require a new ID. Configure a dedicated private state directory per installation.

```json
{"ID":"github:sample","Provider":"github","Project":"sample","Scope":"example/sample","Ready":"factory:ready"}
```

An authorized operator may supply a scoped read token and webhook signing key to the controller through `MINKA_TRACKER_READ` and `MINKA_WEBHOOK_SECRET`. Do not put their values in JSON, shell history, tickets or Git. Use a short-lived credential broker for hosted environments. The CLI forbids comment mode. The library comment method is for trusted outbox consumers and requires a distinct credential.

```sh
minka poll -binding binding.json -base "$BASE_SHA" -state .minka/intake
minka serve -binding binding.json -base "$BASE_SHA" -state .minka/intake
```

For public GitHub Issues, `minka poll -public-read -binding testdata/github-public.json -base "$BASE_SHA" -state .minka/public` uses a credential-free GET. Anonymous mode rejects writes, credentials and other providers. An empty page indicates no matching issue data and does not prove normalization of a real ticket.

The listener binds to loopback only and accepts POST /events. Exposing it requires separate TLS, request controls and an authorized provider. Each poll processes one page with an exclusive binding lease. The controller persists the cursor after accepting the entire page and retains the previous cursor on failure. Repeat the command with the same binding and state directory while `more` is true. Error responses with a retry time postpone another poll. Replay is deduplicated. A live tracker being unavailable never means that a ticket is closed. A verified not-found result cancels dispatch. A GitHub 404 triggers an additional scope read before cancellation. Use `minka refresh -binding binding.json -state "$STATE" -id "$RUN"` to recheck the current revision. Add `-public-read` for anonymous GitHub reads.

## Reviews and final commits

```sh
minka review -binding binding.json -policy review.json -pr "$PR" \
  -sha "$HEAD" -base "$BASE" -spec "$SPEC_DIGEST" -public-read
```

A trusted review file specifies the base branch, numeric reviewer IDs, required GitHub App check identities and, for observing a protected merge, allowed merger IDs. The following numbers are illustrative. Use the real project policy and keep it outside ticket control.

```json
{"Base":"main","Reviewers":[101],"Mergers":[102],"Checks":[{"Name":"verify / checks","AppID":103}]}
```

With no PR number configured, the controller asks GitHub for open pull requests for the exact commit. It accepts a single same-repository head on the required branch and original base. A missing or draft PR parks the run. Conflicts require review. The observed number is pinned with the check manifest. Only a transient service error or a rate-limit response permits a bounded retry. The previous inspection and delay are retained.

Review reads the PR and its reviews twice, requires an allowed independent human approval for the exact head and verifies the latest required check runs. Signed pull, review, check, status and deployment notifications only queue fresh reads. A missed notice becomes eligible for inspection after 60 seconds in a recovery pass. The [read-only merge observer](../../internal/tracker/merge.go) accepts an independent protected squash or two-parent merge during the recorded approval window. It compares the original base, approved tree, actors and evidence, then checks the protected branch tip again after final checks. It has no merge endpoint. A new tree or later commit requires a new review. A configured controller and an operator performing the merge remain external requirements. The intake CLI never starts these actions.

## Status receipts

GitHub issue revisions hash the normalized work fields. Activity that only changes the issue timestamp advances the stored time watermark without creating a new run. A changed requirement, readiness label or dependency still invalidates downstream work.

`Intake.SyncOne` is an operator action. For GitHub, enable a separate write binding with `AllowComments` and the numeric `PublisherID` of the authorized integration. Keep polling, PR checks and agents read-only. Only the status, run identity and operation key appear in a comment. The response must match the exact issue, publisher and payload. A lost reply stays uncertain. `Intake.ReconcileUpdate` reads at most five pages and accepts a single unedited match. Ambiguous or incomplete results require inspection. It has no path to submit a second comment. Other adapters require their own reconciliation readers.

The [receipt transaction](../../internal/store/sync.go) records the confirmation and closes the current production ticket together. Accounting events stay in the audit channel. A late cost measurement cannot create another status comment. Live comment publication requires explicit authorization and remains untested.

## Provider boundaries

| Provider | Scope and readiness | Dependency limits |
| --- | --- | --- |
| [GitHub Issues](https://docs.github.com/en/rest/issues/issue-dependencies) | owner/repository, ready label on open issues, issue events only | Same-repository blockers, incomplete or cross-repository results park work |
| [Linear](https://linear.app/developers/webhooks) | team ID and state ID, scoped GraphQL API key | Inverse blocking relations, park incomplete pages |
| [Jira Cloud](https://developer.atlassian.com/cloud/jira/platform/rest/v3/api-group-issue-search/) | Tenant subdomain, project key, ready status ID, authorized bearer token | Configure DependencyProperty for the blocked-by link direction. Done category closes work |
| [Notion](https://developers.notion.com/reference/query-a-data-source) | data source ID, TitleProperty, BodyProperty, StatusProperty, ready name | Configure DependencyProperty as a relation or explicitly use InternalDependencies |
| [Slack](https://docs.slack.dev/authentication/verifying-requests-from-slack/) | Tenant team ID, explicit C-channel, Actors allowlist, Ready command prefix | Event-only channel messages, internal dependencies by explicit policy. No history search, DMs or bot messages |

The conformance tests use signed synthetic events and local HTTP transports. They do not establish OAuth scopes, webhook subscriptions or live API compatibility. Keep write operations disabled until provider-specific receipt reconciliation is configured.

## First ticket and consent

App login and tracker access are independent. Persist only the binding and a private broker alias. A probe must attest the provider, scope, target, capabilities and freshness. GitHub Issues binds an owner and repository, Jira a project and optional board, Linear a team and project. Other adapters must expose equivalent identity. Create requires explicit write authority and a stable delivery key. Reconcile any uncertain response by provider identity before retrying. Signed webhook and poll deliveries converge on the same normalized ticket revision. Show an issue URL only after a verified provider response. A local ticket has no external sync status.

### Private control API

The control server starts with every external connection disabled. For an operator-managed installation, create a separate private directory, mode `0700`, owned by the service account. Supply its path with `minka serve -tracker-bindings DIR`. Install `bindings.json` and the individual reference files with mode `0600`. The server checks ownership, regular files and link counts. Keep this directory outside all repositories, workspaces and login directories. Do not put credentials in project settings or command arguments.

The registry is an array of grants. Each grant contains `workspace`, `project` and `actor` IDs issued by Minka, a project `alias` matching the configuration binding, `provider`, `scope`, the independently obtained `resource_id` as a string, a positive integer `revision` and a unique `read_ref` filename ending in `.ref`. One registration covers one actor. The registry loads on startup. Increment the grant revision and restart the service when changing authority. Remove the reference file to deny a new operation immediately. Each operation resolves only the references it needs.

Use a single destination per project alias across actors. Optional `repository`, `branch` and `base_sha` constrain plan selection. Branch and base are a pair and require a repository. GitHub always uses the repository named by `scope`. A Jira or Linear read verifies the tracker only. An operator-supplied repository pin for these trackers remains unverified until the independent repository check succeeds. Set `ready` to a label or workflow state ID when available. A status that cannot be mapped remains unknown.

| Provider | Read grant and target | Optional creation grant |
|---|---|---|
| GitHub Issues | `scope` is `owner/repository`. Use the numeric repository ID as `resource_id`. A fine-grained reader needs metadata, issues and contents for that repository. The probe checks issue visibility, repository status and the exact branch head. | Set numeric `publisher_id`. A separate user credential with Issues write must resolve to that ID through `GET /user`. An installation token without a user identity cannot act as this publisher. |
| Jira Cloud | Set `tenant` to the site label, `scope` to the uppercase project key, `resource_id` to the numeric project ID and optionally `board_id` to the numeric board ID. Supply site-compatible Basic credentials as base64 of the service email, a colon and an API token. Restrict the service account to browsing the intended project and selected board. | Set `publisher_subject` to the verified Jira account ID and `issue_type_id` to a numeric top-level issue type. The publisher must be active, with browse and create permissions for the exact project. Creation targets the project. A board filter can exclude new issues. |
| Linear | Use the exact team ID in `scope` and `resource_id`. Supply a dedicated read key. An optional `project_id` additionally requires proof that the team belongs to the project. | Set `project_id` and `publisher_subject` to the project and active Linear user IDs. Give the publisher only the reads needed to verify identity and membership plus permission to create issues in the selected team. |

Top-level provider IDs in the registry are strings except GitHub's `publisher_id`. Use one credential value per reference file with an optional trailing LF. `create_ref` is opt-in and must be distinct from `read_ref` in filename and value. Every read and create registration is independent of [interactive login](login-providers.md). File references and credential bytes never appear in API responses.

### One private GitHub issue

For a bounded test, set `github_issue` on the operator's read-only grant. Pin the branch and base commit. The following example shows the extra object only. Its example window has expired.

```json
{"github_issue":{"owner_id":42,"number":9,"id":551,"issued":1700000000,"until":1700001800}}
```

The three identities are positive integers. The last two fields are Unix seconds with a maximum lifetime of one hour, inclusive start and exclusive end. Each explicit connection check or sync performs at most three authenticated GETs, in order. First verify the private repository, numeric owner and repository IDs, then the pinned ref and commit, then the exact issue number and native ID. Any change stops the read. Listing, search, dependency expansion, comments, publication, redirects and a missing private flag are denied. Missing blocker evidence remains unknown. The operator checks the actual fine-grained GitHub permissions separately. GitHub grants read rights at repository level. Minka restricts its own requests to these routes. Revoking this registration does not delete the provider token.

The connection, selected observation and preview expire no later than the grant. A committed command can return HTTP 200 with `X-Minka-Reconciliation: pending` after interruption. Read the connection status before retrying. Reusing the key only acknowledges the original attempt. The test transport proves the boundaries and replay behavior, while live provider evidence requires a separate owner-authorized run.

### First issue from the control API

Paths below are relative to `/api/v1/workspaces/{workspace}/projects/{project}`. The [project API](../console.md#api-journey) requires TLS, a valid session and editor rights. Each POST needs the exact Origin, JSON, the current CSRF header and an Idempotency-Key. Use one key per intended action and retry the same body with that key. Project configuration requires admin rights.

1. `GET /tracker/bindings` returns the current actor's registered choices under `bindings`. Choose a provider, its alias as `binding` and exact `scope` in the project configuration. A missing grant requires an operator. An empty list does not authorize public access.
2. `POST /connection` with `expected_version` records a `probe_id`. Read `GET /connection` until the same probe returns a terminal status. `verified` reports `verified_reads`, resource and target IDs for ten minutes. Reconnect on expiry. `create_configured` only indicates whether publication may be requested. A credential's actual authority is checked separately before publication.
3. To request publication, send `POST /tickets/preview` with `expected_version`, the draft and `publish_issue` set to true. `GET /tickets/preview` reopens that actor's current preview without extending it or contacting the provider. Inspect the exact target, publisher, title, body and delivery marker. Treat the content as public. GitHub uses a hidden marker. Jira and Linear include a visible marker. Mentions and embedded HTML comments are rejected.
4. After consent send `POST /tickets/confirm` with the preview `digest` and `publish_issue` set to true. The response acknowledges a durable request. Check the ticket for the outcome. A single send reservation precedes the external request. Jira and Linear also require a readback matching the approved content, destination and author.
5. `issue_requested` means no reservation committed. Correct the preflight and explicitly `POST /tickets/{id}/publish` with `revision_digest` and `publish_issue` set to true. For `issue_reserved` or `issue_unknown`, use only `POST /tickets/{id}/sync` with `revision_digest`. The creator can inspect up to five pages using the reader alone. A missing, edited, ambiguous or mismatched result remains unresolved. Never post again to test whether the first request succeeded.
6. `creation_verified` records an external ID, number and verified link. The approved local intake snapshot stays immutable. Missing or nonzero blocker evidence keeps it blocked. Worker execution requires independent authorization.

A single probe or page can make more than one HTTP request. The console checks the active session, actor, role, plan and operation fence before releasing credentials for each request. It reopens the private references and denies an in-flight change of secret. An already transmitted write can still have succeeded. Keep its reservation and inspect the outcome with read permission. A role change, logout or file removal cannot recall a transmitted request. `TestTrackerMidflightRevocationStopsNextRequest` covers these boundaries with synthetic traffic.

### Bounded reconciliation

The CLI holds a provider pause on the binding and retains the previous cursor through restart. The console stores its own scoped retry deadline. The last applicable deadline wins across Retry-After, reset headers and Linear GraphQL throttles, including HTTP 200 with partial data. A blocked call never sleeps inside a lease or advances a page. A lost acknowledgement on a reserved write still requires readback. Treat an implausibly long provider delay as an operator incident. Keep the grant closed while investigating.

`POST /tracker/sync` requires `expected_version`, the current `probe_id` and explicit `confirm_read` set to true. The command returns `sync_id`. It checks the target again, fetches one page of at most 50 entries using the reader, then revalidates membership, session, grant, probe, policy and lease before storing observations. A restart or retry cannot replay the original provider request under the same command key. Use a new key to resume an interrupted attempt. A failed page preserves its previous cursor.

`GET /tracker/sync` reads the actor's projection without contacting a provider. `status`, `updated` and `next` describe the latest attempt. `more` indicates another provider page. Authorize a fresh POST to fetch it. `next_offset` selects more local rows through `GET /tracker/sync?offset=N`. Respect `retry_at` on `rate_limited` and reconnect after the delay. `check_access` or `scope_changed` requires operator review. Removing the reader also blocks access to the cached list.

Items carry the stable native ID, external number, validated URL, normalized and source state, timestamp, content revision and dependency evidence. The projection excludes descriptions and raw payloads. Titles are hidden by default. Enable `show_titles` only for data approved for display. The filter suppresses obvious sensitive strings, email addresses and links. It cannot classify arbitrary personal information.

Older observations cannot overwrite a newer revision. Conflicting revisions at the same timestamp leave the page pending for review. For a verified linked issue, `ticket` identifies the local ticket and `change` can carry a versioned proposal containing the approved base digest, observed digest, sequence and `review_required` status. A proposal emits a scoped event. It never changes the approved text, advances the DAG or grants execution. Missing issues do not imply deletion. The console uses explicit bounded pulls. The existing CLI webhook and polling paths remain separate. Continuous scheduling and automatic status publication from the console remain outside this path.

`TestTrackerProviderJourney` exercises all three providers with a real HTTP control handler and SQLite, with synthetic upstream responses. `TestTrackerCursorRecovery` verifies crash-safe pagination, a transient failure and credential removal. No live issue, provider consent or provider-specific deployment has been verified by these tests.

### Import an existing issue using a read grant

The Settings connection card can link a previously read GitHub issue, Jira issue or Linear issue to a new Minka ticket. The operator chooses a verified row and authors a local draft for project members. Remote descriptions never populate the draft. An imported URL and issue number are visible to authorized project members, even after the creator disconnects. Only select an issue whose reference can be shared with that project.

1. Complete a read probe and one explicit bounded sync. `GET /tracker/sync` supplies `sync_id`, `import_until` and the current page. Choose an unlinked open item with `observed_in` equal to that sync. Cached rows from another page or probe do not qualify.
2. `POST /tracker/imports/preview` under the project with `expected_version`, `probe_id`, `sync_id`, native `id`, `observed_revision` copied from the item revision, and the typed local `draft`. The service confirms the source reference, input fingerprint, current dependency evidence, deadline and `tracker_write=false`. It neither uses the create grant nor contacts the provider.
3. Before the read grant or preview expires, `POST /tracker/imports` with identical fields plus `accepted=true` and the exact `preview_digest`. Reuse the idempotency key for a transport retry. A different scope, wrong creator, expired connection, newer sync or changed draft invalidates the preview. The project and canonical provider ID can map to only one admission.
4. Inspect `tracker_sync=read_import` and `ticket.import.observed_revision`. This evidence is distinct from `creation_verified`. The import archives the original read identity, emits a project event and feeds the existing intake ledger. The publish and delivery reconciliation actions reject imported tickets. A later provider edit creates a separate versioned change observation. No edit can silently replace the local draft.

`TestReadOnlyTrackerImport` uses in-process GitHub, Jira and Linear responses with the real control handler and local database. Live identity grants, third-party issue reads and service-side revocation still require independent provider verification.

### Reviewing an inbound edit

A project member who can edit and created the ticket can request an update after a new issue version appears. The server supplies `tracker_change` on the current ticket only while the actor's registered read grant, verified connection and recent pull all match. The issue must be open. The latest observation for the native issue must match the pending change ID and sequence. A missing page entry cannot be read as a deletion.

1. From **Guidance** on the ticket, open a local revision. The editor starts with the existing local draft. Compare with the source issue before editing. Supply a local title, context, requirements and criteria. The intent does not include raw issue bodies, user handles or a provider token.
2. `POST /tickets/{ticket}/guidance/preview` with the current `revision` and `revision_digest`, `message`, `justification`, `restart_node="intake"` and `tracker_change={change_id,draft}`. A change requires a different draft. Leave `transition` and `after` unset. Questions without a revision intent remain available. If a design already exists, `provide_design` requires a new reviewed package. Browsers submit `proposed_design_json` as original UTF-8 text. Typed clients can still send `proposed_design`. Supplying both fails. The preview binds the exact source and proposed manifest.
3. Review the affected nodes and both drafts, then send the same request to `/guidance` with `accepted=true` and `preview_digest`. An independent approver reviews the corresponding inbox item including the exact candidate manifest where required. The service rechecks the creator's read authority, the latest source, actor permissions, policy, revision and gates. A newer observation supersedes pending reviews. A closed source, revoked grant or expired observation cannot authorize a change.
4. Approval preserves the old records and creates a local revision with `tracker_sync=read_revision` and `ticket.import.change_id`. No write to the issue, agent turn, promotion or deployment is part of this operation.

## Release acceptance revision 03
Implement and verify real issue intake and continuous revision/status reconciliation for Jira, Linear and GitHub Issues per [R3](production-readiness.md#r3--identity-onboarding-and-tracker-sync). Respect minimal grants and provider idempotency; never publish blindly or treat external edits as approval. Synthetic transport tests alone are not complete.
