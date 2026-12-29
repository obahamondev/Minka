# CAT-18 · Workload contract for SPEC-18 revision 04

This is a contract to review, with no completed delivery implied. Admission requires the real PILOT-42 record, distinct measured SPEC and Development turns, exact design approval and both independent checks. The catalog receives a separate request, scope, two sessions, manifest, review and budget. The old catalog example supplies no implementation or evidence.

The [review renewal proposal](../catalog-renewal-review.md) is pending. Revision 04 uses a single admission and time-limited human approval. Expiration stops the run. A review of the proposal cannot authorize an execution or delivery.

The delivery root holds a Go module, static frontend, same-origin Go handler and separately reviewed SQL migration. The release mapping pins every relative path and content digest, the source commit, the design manifest and the immutable test contract. Source and migration review precede publication or application. No credentials, third-party scripts, telemetry, service-role client, automatic migration, anonymous writes or other projects are allowed.

| Endpoint | Required behavior |
| --- | --- |
| `GET /ready` | JSON readiness without identifiers or settings |
| `GET /api/catalog` | Authenticated caller's items |
| `POST /api/catalog` | Create one validated synthetic item for that caller |
| `GET /api/catalog/{id}` | Read one owned item |
| `PATCH /api/catalog/{id}` | Update validated fields of an owned item |
| `POST /api/catalog/{id}/file` | Bounded synthetic upload to private object storage |
| `GET /api/catalog/{id}/file` | Authenticated retrieval with an exact byte comparison |

Use distinct disposable test principals. Validate bearer identity through Supabase Auth, propagate only that user's authorization to PostgREST and private Storage, and enforce owner policies in PostgreSQL and on object access. Derive ownership on the trusted path. Ignore no unknown fields, reject invalid input and return bounded errors without upstream bodies. The browser must never receive a service credential. Anonymous writes and another user's item and file reads must fail. Refresh must retain the same record and file. A successful build, an empty hosting project or an existing evidence page cannot supply these observations.

The release operator separately verifies the free allowance, target allowlist, human authorization, exact CI checks, immutable bundle, migration, deployment ID, READY state, URL and independent HTTP observations. Keep the application behind its approved protection. A blocked or indeterminate operation requires reconciliation before retry.
