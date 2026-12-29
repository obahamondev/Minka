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

| Provider | Scope and private reference | What the read verifies |
|---|---|---|
| GitHub Issues | Exact `owner/repository` matching the configured repository, numeric repository ID, fine-grained read token limited to metadata, issues and contents | Active repository with issues enabled, issue-list visibility and the exact branch head |
| Jira Cloud | `tenant` site label, uppercase project key, numeric project ID and Basic credentials encoded as base64 of the operator email and API token | Project identity and browse permission. Site-based API access only. Board selection is pending |
| Linear | Team ID in both scope and resource fields, dedicated read key | Team identity and issue visibility. Project-specific probing is pending |

The read reference contains one value with an optional trailing LF. Do not reuse a login token. Add `create_ref` and numeric `publisher_id` only for an explicitly authorized GitHub publisher. Use a distinct credential for the intended account, restricted to the same repository with Issues write access. The service checks the account with `GET /user`, rechecks the read scope and reserves the write exactly once. An installation token without a user identity cannot act as this publisher. Creation for other trackers and automatic write-back are disabled.

Under the authenticated [project API](../console.md#api-journey), use these steps.

1. `POST /connection` with `expected_version` records a probe ID. Fetch `GET /connection` to check that ID, status, verified reads and expiry. A read is valid for ten minutes for that actor, policy and registration. Reconnect with a new command key after expiry. `create_configured` describes operator configuration. Only a receipt proves an issue was created.
2. For an external GitHub issue, include `publish_issue` set to true in **both** preview and confirmation. Review the exact repository, publisher, title, body and opaque marker before confirming. Treat the content as public. Mentions and embedded HTML comments are rejected. A confirmation response acknowledges the durable request. Inspect the ticket for the actual outcome.
3. `issue_requested` means no send reservation was committed. Correct the preflight, then explicitly `POST /tickets/{id}/publish` with `revision_digest` and `publish_issue` set to true. For `issue_reserved` or `issue_unknown`, use only `POST /tickets/{id}/sync` with `revision_digest`. The creator can inspect up to 500 recent entries with read access. A missing, edited, ambiguous or mismatched result stays unresolved. Never post again to infer whether the first request succeeded.
4. `creation_verified` records the provider ID, number and URL. The local intake snapshot is linked to that receipt. Missing or nonzero blocker evidence keeps it blocked. The engine still requires independent authorization for execution. This receipt does not track subsequent edits. Continuous sync in this console and external scope changes are pending. Existing webhook and poll commands remain separate.

Tests inject synthetic HTTP responses. No operator account, tracker deployment or real issue has been used to verify this control-plane path.

## Release acceptance revision 03
Implement and verify real issue intake and continuous revision/status reconciliation for Jira, Linear and GitHub Issues per [R3](production-readiness.md#r3--identity-onboarding-and-tracker-sync). Respect minimal grants and provider idempotency; never publish blindly or treat external edits as approval. Synthetic transport tests alone are not complete.
