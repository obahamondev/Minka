# R5 — reviewed catalog release (Vercel + Supabase)

This branch implements release preparation, not the generated catalog. It must consume
the **real reviewed model-produced candidate** from R5, never PILOT-42 or the
deterministic CAT-17 design fixture. No frontend, server, dataset, migrations or
credentials are manufactured by this gate. Offline tests certify the guard's
behavior only, not a hosted deployment.

## Exact isolated resources

| Resource | Binding |
|---|---|
| Vercel team | `team_Uh5rQpSSvJP0ncjAS5Vn2zrM` (existing personal Hobby plan) |
| Vercel project | `minka-catalog-demo` / `prj_6nBk4IYymYbCLqYbSEplzsPGtORZ` (new empty project, default SSO protection) |
| Supabase project | `minka-catalog-demo` / `yzrifpghghdkvsszairu` |
| Repository | `obahamondev/Minka` |

No other Vercel app, custom domain, resource or KŌRA is in scope. Hobby is
for personal/non-commercial evaluation and usage is capped; no plan upgrade,
purchase, paid add-on or new resource is authorized. No general production
release is claimed.

## Reviewed candidate contract

The trusted reviewer supplies the **exact Git SHA** and the exact bytes of a
small external manifest plus a SHA-256 digest. Manifest format (schematic
only; replace every example value with real evidence):

```json
{
  "version": 1,
  "source_sha": "<40 lowercase hex>",
  "candidate_root": "pilots/catalog-r5",
  "spec_digest": "sha256:<approved specification digest>",
  "approval_id": "<recorded operator approval>",
  "team": "team_Uh5rQpSSvJP0ncjAS5Vn2zrM",
  "project": "prj_6nBk4IYymYbCLqYbSEplzsPGtORZ",
  "supabase_ref": "yzrifpghghdkvsszairu",
  "files": {
    "go.mod": "sha256:<digest>",
    "main.go": "sha256:<digest>",
    "public/index.html": "sha256:<digest>",
    "migrations/1.sql": "sha256:<digest>",
    "migrations/2.sql": "sha256:<digest>"
  },
  "frontend_files": ["public/index.html"],
  "migration_files": ["migrations/1.sql"],
  "storage_policy_files": ["migrations/2.sql"],
  "go_package": "."
}
```

The manifest must inventory **every tracked byte** under the candidate root,
including the Go module, API, frontend source/build config, Vercel
configuration and complete reviewed migration(s), without symlinks, submodules,
private env files or keys. `go_package` identifies the Go HTTP server source
(relative directory, or "."), required to listen on `PORT` and serve actual
frontend and API. Use Git blobs from the reviewed commit, not mutable worktree
files. No arbitrary manifest shell command. A genuine generated frontend may
be embedded in the Go server or built by its reviewed Vercel configuration.
Build-time code must not need runtime secrets.

The smoke contract V1 is intentionally **independent of the candidate**:
confirm these routes against the approved functional specification before
releasing; if the generated contract differs, review and version the smoke
suite first, not the candidate to trick a check.

| Route | Required behavior |
|---|---|
| GET `/` | actual catalog HTML, not a fixture |
| GET `/ready` | 200 JSON `status` ready/ok/healthy |
| GET `/api/catalog` | owner-scoped JSON array or `{items: []}` |
| POST `/api/catalog` | authenticated create `{name,description}`, response `{id}`, 200/201 |
| GET `/api/catalog/{id}` | same owner, exact ID and name persisted |
| PATCH `/api/catalog/{id}` | update name/description, fresh read shows change |
| POST `/api/catalog/{id}/file` | authenticated multipart form field `file`, private storage upload |
| GET `/api/catalog/{id}/file` | returns exact private bytes for owner |
| Other owner / anonymous | auth denials for private row/file reads or unauthorized writes, no overwritten record |

Two independent test users are required with their real Supabase Auth sessions.
The smoke runner signs in directly against the pinned Supabase origin using a
publishable key and dedicated user credentials from protected configuration.
It sends only access tokens to the authenticated deployment, refuses redirects,
hashes response bytes, never includes raw bodies/passwords/token values in
evidence and creates a uniquely labelled synthetic item. It does not retry
writes automatically; the operator may clean up that synthetic item after
review. It checks frontend network response, API behaviors and persisted bytes;
full interactive frontend/browser verification and direct RLS isolation SQL
are separate evidence and cannot be inferred from an HTTP 200 alone.

## Independent schema/storage review (required before CD)

Operator independently reviews the exact SQL (no destructive changes, default
deny, row ownership, private Storage objects and least-privilege policies) and
applies **only to the pinned dedicated Supabase project** with explicit
approval. Verify table RLS, all appropriate authenticated SELECT / INSERT /
UPDATE ownership predicates and storage bucket privacy, and negative
cross-tenant DB/Storage operations. Record direct test evidence digest, SQL
file digest map, and timestamp. No migration is automatically executed by
this workflow; no existing application data is touched.

Provide independently approved exact external migration receipt bytes plus
digest, with fields:

```text
version: 1
source_sha: <exact candidate SHA>
manifest_digest: sha256:<exact reviewed inventory>
supabase_ref: yzrifpghghdkvsszairu
status: verified
sql_files: map of every migration_files and storage_policy_files path to reviewed digest
rls_verified: true
storage_private: true
direct_rls_proof: sha256:<actual independent proof>
verified_at: <ISO 8601 UTC timestamp, <=1h old>
```

Hashes bind review, not identity. Reviewers authenticate the authoritative
CI run and actual schema inspection before granting the deployment
environment. Do not enter synthetic success in the receipt.

## Workflow and trust boundary

`.github/workflows/minka-vercel-catalog.yml`:

1. **Push to branch** `codex/vercel-catalog-r4` only runs offline adapter tests.
2. A trusted `workflow_dispatch` (available when workflow is on default branch)
   or `workflow_call` can build independently using `source_sha`,
   `reviewed_manifest`, `manifest_digest`, `vercel_cli_version` (exact reviewed
   semver). `perform_deploy` defaults false. Neither mode deploys as part of
   ordinary branch pushes.
3. Candidate job inventories exact Git blobs into a new directory and runs Go
   module verification/vet/test/build and Vercel prebuild. It has read-only
   repository access, **no provider secrets**; no server-side secrets are
   pulled into candidate build. The non-secret `.vercel/project.json` binding
   and empty production env cache are deliberately created only for offline
   local prebuild. If the reviewed CLI requires remote auth during build,
   report blocked; do not inject production secrets as a workaround.
4. Archive only Build Output API v3 output as a deterministic, size-bounded
   tar (not source tree, env, git config or credentials), hash it, bind
   exact source/manifest/run/destination. The archive extractor rejects links,
   unsafe paths, duplicate entries and tampering. If builder emits a symlink
   or other unsupported shape, require independent review, do not skip check.
5. Enable staging **only on the reviewed protected branch** with
   `perform_deploy=true`, current signed-off migration receipt and required
   reviewer on GitHub environment `minka-catalog-release`. GitHub environment
   protection must be configured out-of-band to approve exact controller SHA,
   candidate SHA, manifest and artifact digest; YAML cannot create that trust.
   The deployment job downloads exact sealed package from the same authenticated
   run, verifies receipt and artifact, installs reviewed Vercel CLI before
   injecting token, and executes **only prebuilt publication**, not candidate
   build scripts, with `VERCEL_TOKEN` scoped to that step.
6. First Vercel deployment defaults to production. Explicit
   `--prod --skip-domain` avoids assigning production domains. Query the exact
   returned hostname on provider API; require project ID, READY, source and
   artifact metadata, unassigned alias / not PROMOTED. No automatic promote.
   Unknown upload response stops; inspect same operation, never blindly retry.
7. Separate protected environment `minka-catalog-smoke` with two dedicated
   synthetic users runs the independent smoke. If any assertion fails, no
   success receipt is emitted; inspect actual deployment and stop. Verify
   interactive frontend and direct DB/Storage RLS separately and attach
   evidence. No provider secrets in CI artifacts.

Environment configuration prerequisites (names only, configure privately):
- On **Vercel**, the exact runtime Supabase URL/publishable key and any
  least-privilege server runtime database/auth configuration required by the
  actual reviewed candidate. No service-role credential in browser, metadata,
  candidate job or repository. Vercel default deployment protection stays enabled.
- In GitHub `minka-catalog-release`: existing approved scoped `VERCEL_TOKEN`.
  No token created by this branch. If no such token is available, keep
  prebuilt publication blocked. Root may use authorized Vercel connector
  source deployment only after explicit reviewed source/artifact verification;
  distinguish remote source rebuild from independently sealed prebuilt.
- In `minka-catalog-smoke`: `CATALOG_VERCEL_BYPASS` (existing approved protection
  mechanism), `CATALOG_SUPABASE_PUBLISHABLE_KEY` (publishable only),
  `CATALOG_TEST_A_EMAIL`, `CATALOG_TEST_A_PASSWORD`,
  `CATALOG_TEST_B_EMAIL`, `CATALOG_TEST_B_PASSWORD`.
  No credentials are created, copied, printed or committed by this branch.
- Require review of actual candidate API, auth session and schema before
  enabling deployment or smoke write credentials.

Official docs: [Go runtime](https://vercel.com/docs/functions/runtimes/go),
[prebuilt](https://vercel.com/docs/cli/build),
[deploy metadata and skip-domain](https://vercel.com/docs/cli/deploy),
[promotion](https://vercel.com/docs/deployments/promoting-a-deployment),
[Supabase RLS](https://supabase.com/docs/guides/database/postgres/row-level-security),
[Storage access control](https://supabase.com/docs/guides/storage/security/access-control).

## Evidence, recovery and status

The build receipt carries exact reviewed SHA, manifest digest, artifact digest,
spec digest, run ID, team/project and Supabase ref. The typed Go
`ImportCatalogBuild` requires an external authenticated provenance verifier
and exact independent check set. It does not self-certify artifact authenticity.
The catalog-specific smoke receipt carries genuine provider deployment ID,
URL, READY, stage target, no promotion, exact identity and independent
per-request status/digest/timestamp. `ValidateCatalogSmoke` checks the receipt
structure; the caller must independently authenticate hosted URL and CI job
evidence before binding it to release. Existing Broker remains authoritative
for timed health observation, target permit, promotion and recovery. This
branch does not implement general promotion or rollback: a new reviewed
grant and historical known-good release are required. A first staged
deployment has no previous known-good revision.

**Current status:** project allocated empty; no reviewed catalog candidate,
actual independent hosted CI build or deployment in this change; no Supabase
migration, live smoke, traffic promotion or runtime credential setup.
Blocked stages must be reported as such.
