# Technical specification

example · catalog · CAT-17 · r1  
Proposed design · sha256:7cf1fe9f8b457e509432030821411938562d3263de3f6d944bd868f9063f4e97

## Requirement

- Look up a catalog item by its stable identifier.

## Outcome

- A client can distinguish a missing item from a valid item.

## Constraints

- Read-only application identity with row-level access limited to the caller.
- Serve reads during the additive schema change.

## Decision

- Use the existing container service and managed PostgreSQL database for indexed lookups.
- go · go-container · oci · ecs-fargate · supabase
- 65b16810844994ac499b45bf4f184fec023bd74d

## Environments

- catalog-preview catalog-live

## Alternatives

- A request-driven function would need a separate connection budget.

## Interfaces

- GET /catalog/{id}

## Non-goals

- No catalog mutations or destructive schema changes.

## Acceptance criteria

- AC-01 · GET /catalog/blue → HTTP 200 with item blue · staging / lookup-existing
- AC-02 · GET /catalog/missing → HTTP 404 · ci / lookup-missing
- AC-03 · Query a row inserted before expansion → Old and new readers return the same identifier · ci / read-compatibility

## Tasks and dependencies

- expand · migrations/expand.sql · AC-03
- route · catalog.go, catalog_test.go · AC-01, AC-02 · ← expand

## Data migration

- expand-contract Run both application versions against the expanded schema before retiring the old read path. Pause promotion and correct the new index with a reviewed follow-up migration.

## Risk

- medium
- NewScope=false · NewRegion=false · ProductionChange=false · Destructive=false

## Rollout

- Apply the additive schema in staging and verify both application revisions before release.

## Rollback

- Restore the last verified application digest and retain the nullable column.

## Limits and estimate

- 6 turns · 1 attempts · 1 rework · 1200 s · 18000 tokens · 0 USD cap
- Estimate / Estimación · unknown

## Open questions

- —
