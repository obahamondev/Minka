# Scope Guardian and Status Summarizer

These read-only helpers extend the [runtime](runtime.md) and [UI-01](ui.md) contracts.
[Go implementation and tests](../../internal/guidance) use the workflow pinned to a
ticket revision. Both helpers run without a model, credentials, network or storage.
Only the controller can request an Inbox decision or enqueue work.

## Review a proposed change

After authorizing the actor, load the workspace, project, ticket, revision, workflow
and current acceptance criteria together. Populate `Before` from that record.
Omitting `After` retains the current criteria. An explicit empty list is invalid.
Pass only public, sanitized request fields. Message and justification each allow
2,048 bytes. Each list allows 32 distinct criteria of up to 512 bytes each.

The following Go snippets use synthetic inputs within the Minka module and assume
an enclosing function returning `error`. The root package is `minka` and the
other imports are `internal/workflow` and `internal/guidance`.

```go
scope := guidance.Scope{Workspace: "demo", Project: "api", Ticket: "DEMO-7", Revision: 3}
w, err := workflow.Parse(minka.DeliveryWorkflow())
if err != nil {
    return err
}
proposal, err := guidance.Plan(scope, guidance.Request{
    Message:       "Add a readiness check",
    Justification: "Clients need to know when the API can serve requests",
    Before:        []string{"GET /health returns 200"},
    After:         []string{"GET /health returns 200", "GET /ready returns 200"},
    RestartNode:   "build",
}, w)
if err != nil {
    return err
}
```

- `clarification` offers an explanation or examples for a question ending in
  `?` without structural changes or a justification. Free text has no authority.
- `needs_input` requests intent or a missing justification via structured
  questions. Save the response against the same revision and plan again.
- `change` carries the diff, review risks, alternatives and `requires_approval`.
  Here `proposal.RestartNode` is `spec` because changing acceptance criteria
  invalidates the spec review. Intake and triage can be selected for earlier
  changes. Unknown, disabled and wait nodes cannot be requested as restart points.

`Affected` follows enabled dependencies forward from the restart node. `Gates`
identifies affected waits that must be evaluated again. In the example these
include `spec_gate`, `ci_merge_gate` and `promotion_gate`. Preserve old evidence.
The preview neither grants approval nor invalidates stored results. Incremental
tokens, USD micros, lost seconds and ETA remain null without measured support.

Bind the review to `proposal.Digest`, which covers the request, scope, workflow
hash and proposed impact. Retain the sanitized justification in the review record.
Before applying a decision, recheck membership, actor privileges, revision,
budget, gates and the recomputed digest in the controller. A changed digest
requires a new review. A digest alone never authenticates a caller.

## Summarize a scoped event window

The server must restrict the source query to the authorized scope. Set `Origin`
when adapting records from multiple sources for a second scope check. Classify
public actions into bounded codes. Exclude transcripts, private reasoning, raw
logs and secrets. Optional `Evidence` accepts a commit SHA or SHA-256 digest.
Resolve links only after separately authorizing access to the referenced object.

```go
waiting := guidance.Event{
    Origin: &scope, Seq: 12, Phase: "spec", Kind: "input.requested",
    State: "waiting", Blocker: "spec_gate", Next: "review_spec",
}
summary, err := guidance.Summarize(scope, []guidance.Event{
    waiting,
    {Origin: &scope, Seq: 7, Phase: "spec", Kind: "turn.completed", State: "succeeded"},
    waiting,
})
if err != nil {
    return err
}
// summary.EventIDs is [7, 12]. summary.Latest.Next is "review_spec".
```

Use at most 256 records per projection. Identical replays collapse by sequence.
Conflicting replays fail. On reconnect reconcile from the scoped snapshot and
cursor before rendering. Sequence gaps can include other tickets. Each phase
reports its latest observation in this window. The ordered IDs cite the source.
A missing phase has no observation in the window. An empty window has no latest state.

Only attach normalized, cumulative ticket usage snapshots. The latest supplied
snapshot wins and `usage_at` identifies its event. Keep settled and estimated USD
micros distinct. Estimates require a tariff ID. Null means unknown, including
when the latest event supplies no current ETA range and source. The cache key
binds workspace, project, ticket, revision, sequence and event content.

## Optional asynchronous assistance

A scheduler can supply a short-lived `Reservation` after independently reserving
quota. The grant is a digest reference. Keep credentials outside the package.

```go
// Reuse an advisor per service. Supply a separately authorized reservation per job.
advisor := guidance.NewAdvisor()
hint, ready := advisor.Highlights(summary, reservation)
if ready {
    // Highlight only the observed sequences in hint.EventIDs.
    _ = hint.EventIDs
}
// Always return the deterministic summary immediately.
```

`Guide(proposal, reservation)` selects from existing alternatives.
`Highlights(summary, reservation)` selects up to seven distinct source event IDs.
Requests with no valid reservation, a busy queue, pending work or a cache miss
fall back immediately. The in-memory queue and cache each have a 32-entry bound.
Jobs expire within 15 seconds and allow at most 2,048 tokens. Keys include role,
model and source digest. Repeated requests reuse pending or cached work.

An authorized consumer of `Jobs()` must recheck scope, reservation, allowed model,
token and time limits before reading a sanitized projection, cancel expired work
and settle actual usage independently. `Complete(job, hint)` rejects stale,
duplicate or out-of-scope replies. Hints carry no commands, approvals, invented
metrics or free-form responses. Provider transport and budget settlement remain
external to this contract. No live inference is exercised by the tests.

Run `go test -race ./internal/guidance` for change routing, dependency impact,
evidence replay, cross-workspace rejection and advisory limits.

## Release acceptance revision 03
[R4](production-readiness.md#r4--governance-and-recovery) requires real actor/revision approval, risk and cost provenance, persisted change proposals, deterministic event summaries and safe recovery. Scope Guardian remains advisory. No approval or policy grant can be inferred from model output.

### Console review protocol

Use the authenticated, same-origin API. Let `P` denote
`/api/v1/workspaces/{workspace}/projects/{project}` and `T` denote
`P/tickets/{ticket}`. Each JSON POST needs the session's CSRF header, exact
origin and a fresh `Idempotency-Key`. On a transport retry reuse that key and
the exact body. Reusing a key with different input produces a conflict.

1. Read `GET T/governance`. It returns the current scope, revision and policy
   digests, `timeline`, `budget`, `warnings`, `remaining_checks`,
   `can_request_change` and up to 100 requests with actor-specific
   `allowed_decisions`. Use `?revision=N` to read history. After a disconnect,
   reconcile from the project snapshot and read this view again.
2. The creator with at least editor access posts the proposed material change to
   `T/guidance/preview`. Copy the revision and digest from the current ticket.
   Send `message`, `justification`, optional `restart_node` and the full new
   `after` criteria list if changing acceptance. The current list comes from
   storage. A preview records a command receipt without opening a request or
   moving a stage.
3. Read `next`. For `provide_design`, supply `proposed_design` for the next
   revision and preview again. Inspect `before`, `manifest_digest` and
   `delta`. For `resolve_blockers`, address `budget.blockers` first. For
   `confirm_change`, show the impact and obtain explicit acceptance before
   posting the same fields plus `preview_digest` and `accepted: true` to
   `T/guidance`. This creates a pending request for independent review.
4. A different project admin or owner posts `revision`, exact `subject`,
   `decision` (`approve` or `reject`) and `reason` to
   `P/inbox/{id}/decision`. To approve a staged design, include the reviewed
   `proposal.package.manifest_digest` as `manifest_digest`. Approval verifies
   the rendered package, actor, policy, DAG impact and ledger snapshot again.
   The response and old revision remain available for audit.

A simple question can go directly to `T/guidance` for clarification.
A preview with `next: answer_question` offers a structured prompt. Posting
the incomplete request to `T/guidance` creates the corresponding Inbox entry.
Only its author can submit `decision: answer` with a reason and answer.
The response includes the recorded answer digest and a `draft_guidance` object
to review or refine. Reuse it as input to a fresh preview. An answer never
grants permission to execute.

### Limits and evidence

- The preview lasts 15 minutes. Its digest binds the creator, membership version,
  scope, policy, revision, proposed content, observed budget and affected outputs.
  One preview can create one request. A request has its own 15-minute lifetime.
  A stale or already consumed preview requires a fresh review. A new revision or
  loss of author access supersedes conflicting pending requests with audit events.
- `impact.criteria_diff` preserves positional acceptance IDs, including reorders.
  `impact.affected` and `impact.gates` follow the pinned graph. A restart point
  is advisory. `remaining_checks` includes unmet upstream gates even if a later
  node was selected. `affected_outputs` lists observed output digests only.
- `budget.usage` comes from the cumulative ticket ledger. A portable observation
  instead cites its read-only journal. Reservations and settled USD micros stay
  separate. Unmeasured amounts, future spend, lost time, technical debt and ETA
  remain null. A saturated quota, unresolved usage or in-flight work blocks
  material confirmation. The review cannot grant worker access or cloud spend.
- Local changes create a new immutable revision and admission intent. The
  projection describes affected work. Dispatch, reuse of execution results and
  promotion still require independent runtime checks and evidence. An
  [observed tracker edit](trackers.md#reviewing-an-inbound-edit) can start an
  independently reviewed local revision. Imported pilot evidence remains read-only.

Run the focused checks from the Go module root.

```sh
go test ./internal/console -run '^(TestGovernance.*|TestReviewBudgetLimits|TestScopedJourney|TestRevocationCancelsPendingReview)$'
go test ./internal/guidance ./internal/store -run '^(TestGovernanceProjection|TestSafeChangePlan|TestScopedSummary|TestRevisionBudget|TestInterruptedUsageCarried|TestExpiredTurn|TestExpiredWaitAndEffect|TestHumanMergeWait)$'
go test ./internal/engine -run '^TestCheckOutcomes$'
```

### Public ticket conversation

`GET T/thread?revision=R&at=CURSOR` returns the latest 32 visible records for exactly one project, ticket and revision. The caller must already have viewer access. `CURSOR` comes from the project snapshot. A nonzero `before` is the first sequence on the page. Pass it as `&before=N` to read earlier records in the same scope. Pages are chronological and nonoverlapping. Reload the snapshot on HTTP 410. The existing SSE stream tells the reader when to fetch fresh state.

An entry refers to a project sequence, phase, state, occurrence time and subject digest. A creator message, reviewer response, deterministic clarification and imported observation have distinct sources. Only public typed fields may be rendered. The service checks the proposal against its original revision and subject, and the decision against its event and responder. It excludes raw prompts, tool arguments, account names, tokens for authentication, private reasoning and serialized proposal blobs. Import times describe recording of the observation. Use attempt evidence for actual turn times.

An answered input can supply `draft_guidance` only to the creator who still has editor access on the current revision and policy. The draft grants no authority. Loading it does not send a message, create a request, start a worker or replay a past decision. A new impact preview and explicit confirmation are necessary for material changes. Older revisions stay readable within the current grant.
