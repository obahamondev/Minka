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

The listener binds to loopback only and accepts POST /events. Exposing it requires separate TLS, request controls and an authorized provider. Poll returns an opaque next cursor. Persist it after success and periodically overlap the newest page. Replay is deduplicated. A live tracker being unavailable never means that a ticket is closed. A verified not-found result cancels dispatch.

| Provider | Scope and readiness | Dependency limits |
| --- | --- | --- |
| [GitHub Issues](https://docs.github.com/en/rest/issues/issue-dependencies) | owner/repository, ready label on open issues, issue events only | Same-repository blockers, incomplete or cross-repository results park work |
| [Linear](https://linear.app/developers/webhooks) | team ID and state ID, scoped GraphQL API key | Inverse blocking relations, park incomplete pages |
| [Jira Cloud](https://developer.atlassian.com/cloud/jira/platform/rest/v3/api-group-issue-search/) | Tenant subdomain, project key, ready status ID, authorized bearer token | Configure DependencyProperty for the blocked-by link direction. Done category closes work |
| [Notion](https://developers.notion.com/reference/query-a-data-source) | data source ID, TitleProperty, BodyProperty, StatusProperty, ready name | Configure DependencyProperty as a relation or explicitly use InternalDependencies |
| [Slack](https://docs.slack.dev/authentication/verifying-requests-from-slack/) | Tenant team ID, explicit C-channel, Actors allowlist, Ready command prefix | Event-only channel messages, internal dependencies by explicit policy. No history search, DMs or bot messages |

The conformance tests use signed synthetic events and local HTTP transports. They do not establish OAuth scopes, webhook subscriptions or live API compatibility. Keep write operations disabled until provider-specific receipt reconciliation is configured.
