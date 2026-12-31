# SAMPLE-17

## Outcome
Expose a readiness signal on the local HTTP service.

## Requirements and acceptance
- AC-01: GET /healthz returns 200, application/json and status "ok".
- AC-02: POST /healthz returns 405.
- AC-03: GET /healthz/missing returns 404.

## Boundaries
No database, remote checks, credentials or public listener. This does not certify downstream dependencies.

## Risk and rollout
Low risk. Build for local verification only. Discard the standalone binary to roll back.
