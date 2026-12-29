# CAT-18 · One additional review window

**Decision pending · 29 December 2026 · No operational change.** The catalog's recorded SPEC used 528 tokens. The operator reported 18 criteria and ten validated artifacts plus the manifest. The original review ended at 13:56:47 UTC without a decision. Those are historical operator observations. This repository contains no private catalog proof. The real pilot and catalog have separate evidence.

## Decision for the owner

* **Keep closed** is the default. Preserve the original state and read status only.
* **Authorize development and security review of the one-window policy below** permits an implementation to be reviewed separately. It does not migrate a journal, renew this ticket, accept the design, buy usage or start a model. Any handoff of this specific record would need an explicit decision bound to both exact controller revisions, the production storage mechanism and this contract. A different authorization would still be required for the design.

An appropriate answer to the first policy question is “Review the one-window policy for CAT-18, leaving the existing run stopped.” In Spanish, “Revisar la política de una única ventana adicional para CAT-18 y mantener detenida la ejecución actual.”

## What prevents a routine retry

[Admission and reopening](../internal/portable/catalog.go) pin the exact clean controller SHA, request, signed CLI and identity via the prerequisite, policy, tests, original pilot evidence and the canonical directory binding. Review checks the original SPEC claim, answer and rendered bytes. Today the subject binds the request, turn proof and manifest. The deadline is the earlier of 30 minutes after SPEC began or 15 minutes after the decision. A new binary cannot take over the old controller's state. A late approval cannot move that deadline. A hypothetical extension changes both trust and timing.

## Proposed delta to the single ledger

| Invariant | Required behavior before any activation |
| --- | --- |
| Original admission | Stop writers. Verify the original owner, private roots, request, binding, prerequisite and native account using the original trusted verifier. Revalidate the recorded SPEC, criteria, manifest and all ten files byte for byte. Detect existing decisions, denials, revocations, development claims, results and receipts. Preserve the original bytes. No replacement directory or second admission. |
| Explicit handoff | A reviewed, time-limited handoff binds the workspace, project, CAT-18, original pilot binding and proof, request, both controller SHAs, complete prior decision or absence, SPEC proof, manifest, reviewer, requester and budget. Preserve the original source parent. Any change in model, policy, schema, tests, renderer, inputs or approval authority requires separate review. |
| Single review increment | Only after the full original window expires, with no claim or result, permit a human requester to give a specific reason. Append generation 2 exactly once under the protected prior head. Design revision v1, SPEC output, manifest and 528 spent tokens remain unchanged. The ceiling stays at 30,000. A price remains unknown until measured. |
| Independent decision | Present all four views and a diff showing unchanged technical content and the changed authority, clock and remaining budget. A different authorized human explicitly accepts the new subject and exact manifest or rejects them. The subject binds the handoff, prior head, request event including reason and actor, generation, deadline and remaining tokens. Retain earlier grants as history. No previous approval or decision ID is valid for generation 2. |
| Time and claims | Use trusted monotonic ordering and UTC deadlines. End review at the earlier of handoff expiry or request + 30 minutes. End any execution at the earlier of review expiry or acceptance + 15 minutes. Equality is expired. Recheck permissions, clock, budget, native account and sandbox before a single fenced development claim and at completion. No SPEC regeneration. No further extension. |
| Failure | A rejection, revoked role, uncertain clock, unknown claim, changed scope, missing proof or conflicting action stops the operation. Reconcile an unresolved claim against the original attempt. Never repeat completed work. Deployment, migration, publication and spending remain separately gated. |

A future writer must make the expected head, authenticated actor, idempotency key, action digest and append atomic **inside the original admission**. Exact retries return the recorded result with its original deadline. Key reuse with a different body fails. Only one competing decision may win. On restart verify strict decoding, predecessor links, all pinned bytes and an independently protected latest head. An ordinary hash chain alone cannot detect restoration of an old valid prefix. If durable rollback detection and safe fencing of the old controller are unavailable, keep the handoff disabled.

## Review evidence

[Executable criteria](../internal/portable/catalog_review_proposal_test.go) compile only in Go tests. They render one temporary synthetic SPEC through the existing compiler and verifier. The projection has no admitted pilot. The tests take candidate observations in memory and never write to either operator ledger.

```sh
go test -race -mod=readonly -count=1 -run '^TestCatalogProposal$' -v ./internal/portable
```

| Check | What it establishes |
| --- | --- |
| ExpiredScope | A live original window, exhausted budget, missing mandate, unchanged controller, self-review, wrong subject or manifest and skipped generation fail. Shorter handoff validity wins. |
| ExpiryAndInvalidation | A request alone grants nothing. The last instant before each deadline passes. Equality, stale grants, altered artifacts and earlier decision IDs fail. |
| IsolationAndRestart | Cross-scope substitutions, changed receipts, policy, tests, claim ambiguity, tampering, truncation, reordering and duplicate records fail. Strict JSON replay returns the same view and deadline. |
| ConcurrentReview | Sixteen competing observations under one in-memory compare-and-swap yield one winner. |

**Still required for implementation.** Authenticate authority outside the submission, provide original-controller handoff and revocation, prove a crash-safe transactional append with process fencing and an independent rollback anchor, fault-inject at each write, validate idempotent retries and stale grants across processes, and review the downstream evidence verifier. The tests model these boundaries using trusted inputs. They establish no live recovery capability.
