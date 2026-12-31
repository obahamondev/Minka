# Review and bind a project

A project combines a workflow with separately reviewed constraints. The sample configuration is deliberately inert. The repository, people, model alias, issuer and image digests are examples. There are no credentials, executable commands or implicit approvals.

```sh
go build -trimpath -o minka ./cmd/minka
./minka project -config testdata/project-preview.json -workflow workflows/project-preview.yaml
```

The command validates configuration offline. Expect six role schemas, zero maximum cloud spend, no production profile and `Authorized=false`. It checks the graph, provider protocol, permitted file paths, required checks and reviewers, independent worker identities, destination, quote, cap and rollback reserve. It rejects the demonstration graph. A successful check makes no request and acquires no lease.

## Operator composition

[Project.Bind](../../internal/engine/factory.go) accepts a [project](../../internal/engine/project.go), a validated graph and trusted services. The installation supplies the following capabilities.

* A SQLite or PostgreSQL state handle and immutable object store.
* The read-only issue adapter and GitHub repository adapter. These may point to different projects on different providers, provided both bind to the same internal project. Only signed and scoped signals can wake inspections.
* A runtime implementing the declared protocol and capabilities. An external authorizer permits each role separately. The developer checkout must be sealed and inspected independently before recording a candidate.
* A checker bound to an immutable image, a decision verifier and, when needed, a resolver for already admitted child tickets.
* A protected build reader and provenance verifier, and an experimental delivery broker with independently authorized grants. Missing authorities stop the corresponding operation. A deployment profile alone cannot move traffic.

Use `Poll` for one page or pass the handler to an authenticated ingress at `POST /events`. Neither path launches work. Call `Advance` with an explicit run ID. Use `Decide` for a current review subject and `Reconcile` to inspect an uncertain delivery. No automatic merge API is present. A protected pull request must be merged separately. The GitHub adapter discovers a unique same-repository PR from the candidate and verifies checks on the exact SHA.

A policy change never adopts prior work. The controller fingerprints the source and repository separately, freezes reviewed configuration and checks the profile on every continuation. Modify the approved input and admit a new revision if a new policy is necessary. A workflow wait releases the worker. The ticket report distinguishes turn reservations from observed turns.

`TestBoundProject` uses an in-memory GitHub response and a scripted runtime with real SQLite transitions, an explicit denied role and a changed review policy. It provides no evidence of live model access, human authorization, repository changes or cloud deployment. See the [scope matrix](../acceptance.md).

## Identity and project setup

Use the [acceptance map](../acceptance.md) and [first-session journey](ui.md#recorrido-de-acceso-y-operación) together. The application user ID is stable across sessions. A verified issuer and subject map to that ID only through explicit provisioning. Workspace membership and project scope are checked on every request. Owner and admin can configure, editors may propose work and viewers may read. Manual transitions additionally require the exact ticket creator. No membership overrides an execution gate.

Store onboarding drafts with an optimistic version. A preview binds project, actor, policy, inputs and workflow revision. Confirmation uses a scoped idempotency key. Keep the intent durable while blocked. Never schedule from browser state alone.

## Human design review

Project binding includes a versioned architecture/data/functional review package per ticket and spec revision as defined in [design artifacts](design-artifacts.md). Read and export permissions use the workspace/project/ticket authorization boundary. Owners/editors may propose changes subject to the existing creator and approval policies; neither presentation nor summaries can grant execution authority. Confirmation binds the immutable manifest and its digest, not whatever happens to be currently displayed.

## Release acceptance revision 03
[R3](production-readiness.md#r3--identity-onboarding-and-tracker-sync) and [R4](production-readiness.md#r4--governance-and-recovery) require the actual first-login/project/ticket journey, enforced namespace RBAC, durable approval/revision records, scoped transitions and reconciliation. Identity and tracker connectivity are verified separately.
