# R5 · Release review for the private CAT-18 catalog

This gate covers only the dedicated `minka-catalog-demo` project on the existing Vercel Hobby team and its dedicated Supabase project. The exact team, project and Supabase identifiers are pinned in [the receiver](../../internal/release/catalog.go). This is a personal evaluation. Reconcile the real account, free allowance, project state, reviewers and cost before any provider operation. Stop on a charge, a plan change, an unrelated resource or an ambiguous response.

The [delivery contract](catalog-delivery.md) and [operator handoff](../catalog-execution.md) apply. The original pilot must pass before CAT-18 starts. The controller has no general grant to deploy. An allocated empty project, a local control test and a prepared workflow provide no evidence of an application running on a provider.

## Inventory from the reviewed ticket

1. Finish CAT-18 in its original journal. Ensure the human approved the exact SPEC digest, the source was reviewed and the independent CAT-18 build and QA jobs passed on the child commit.
2. Run `catalog_ticket receipt` as documented. It writes the immutable `review-<run>-<attempt>.json` beside the private receipt. Its exact byte digest is `ReleaseInventory`. Use this compact file as produced, without reformatting, appending a newline or substituting an example. Review all eleven file digests. Keep the journal, controller state, provider data and credentials outside GitHub.
3. Verify the inventory with the operator binary compiled from the **clean parent commit**. A separate public GitHub Actions lookup checks the SHA, attempt, immutable contract, tree and two independent jobs. The verifier reads no access token.

```sh
"$C" verify-release -sha "$CANDIDATE_SHA" -digest "$INVENTORY_DIGEST" \
  < "$STATE/review-$RUN-$ATTEMPT.json"
```

Version 2 of [the canonical inventory](../../internal/release/catalog_manifest.go) pins the controller base, source, contract policy, approved SPEC manifest, prior decision digest, candidate digest, run, attempt, proof, and target identifiers. The SPEC decision cannot authorize a release. The source root is `pilots/CAT-18`, package `.`. Only regular mode 100644 Git blobs under this root qualify.

| Role | Exact relative files |
| --- | --- |
| Generated logic | `catalog.go` |
| Generated frontend | `public/index.html`, `public/app.js`, `public/theme.css` |
| Trusted runtime | `go.mod`, `main.go`, `vercel.json`, `internal/cataloghost/host.go`, `internal/catalogkit/service.go` |
| Schema and RLS | `supabase/migrations/20261229063118_catalog_items.sql` |
| Private Storage | `supabase/migrations/20261229063137_catalog_storage.sql` |

The Go process listens on `PORT` and serves the embedded assets and API on one origin. No generated code runs in the operator process. The independent candidate workflow runs QA in the designated isolated runner before packaging. The release build checks out the candidate independently, verifies the inventory, compiles the dependency-free Go package and builds a Vercel prebuilt artifact without runtime credentials.

## Operator decisions before any write

A push to `codex/product-integration` can run adapter checks only. The workflow has no scheduled deployment, PR deployment or implicit secrets. GitHub requires a workflow registered on the default branch to make manual dispatch available. If registration or protected environments are missing, keep release blocked. This change leaves the default branch untouched.

- Use the reviewed release workflow, controller SHA, exact candidate SHA, inventory and digest, and an audited fixed CLI version. Verify the Go runner, project link metadata, prebuilt provenance and artifact digest independently. Stop on a missing tool, missing source approval, untrusted package or unsupported Vercel output. Never pull hosted secrets into the build.
- Apply SQL only after a separate human decision for the exact project and both SQL digests. Verify direct PostgreSQL RLS and private Storage access with two dedicated disposable users. Record evidence of allowed owner operations, anonymous denials and cross-owner denials. The workflow neither applies SQL nor creates users. Its migration receipt check validates identity and freshness. The operator must authenticate the evidence behind that receipt.
- The migration receipt is a single JSON object. It must use version 1, `source_sha`, `manifest_digest`, `supabase_ref`, `status` equal to `verified`, `sql_files` containing both relative names and their exact SHA-256 digests, `rls_verified` and `storage_private` both true, `direct_rls_proof` as a SHA-256 digest, and `verified_at` as an aware UTC timestamp no older than one hour. Supply the digest of the exact receipt bytes separately.
- Use the protected `minka-catalog-release` and `minka-catalog-smoke` GitHub environments, restricted to the reviewed repository and protected integration branch. Require independent reviewers and prohibit self-approval. Keep the exact project-scoped deployment credential in the release environment. The smoke environment has only the dedicated automation protection credential, publishable Supabase key and two synthetic account credentials. The hosted runtime requires `SUPABASE_URL` for the pinned project and `SUPABASE_PUBLISHABLE_KEY`. A service-role key is forbidden.
- Vercel treats the [first deployment of a new project as production](https://vercel.com/docs/git/external-pipelines). This requires explicit consent for a **staged production target without domain assignment**. An approval for preview alone is insufficient. Verify default access protection, an empty deployment history and no Git link. Preserve access protection. An inability to establish the deployment type or zero-cost allowance stops the operation.

The release job requires manual dispatch, `perform_deploy=true`, attempt one, branch protection and an independently reviewed environment variable `CATALOG_APPROVED_ZERO_COST_STAGE`. At review time the authorized operator binds the exact tuple below using SHA-256 over UTF-8 values separated and terminated by a single LF, with the `sha256:` prefix. The variable is an additional integrity check. Only a real independent review in the protected environment supplies authorization. Leave it unset when approval or a zero-cost prerequisite is missing.

```text
staged-production-no-domain-zero-cost-v1
GitHub release run ID
GitHub release attempt
Controller commit SHA
Candidate commit SHA
Inventory digest
Prebuilt tar digest
Migration receipt digest
Reviewed Vercel CLI version
```

## Receipt and reconciliation

The release job restores the sealed bytes and uses `--prebuilt --prod --skip-domain`. No custom domain, promotion, other application or general CD is in scope. The Vercel API must confirm the precise deployment ID, project, deployment host, READY state, staged substate, no assigned alias and matching metadata. Missing evidence stops the path before the authenticated smoke. Inspect the actual provider after any ambiguous upload. Never retry a write blindly.

The `catalog.http.v2` smoke records 25 ordered checks. Each contains only its label, status, SHA-256 of the response body and observation time. Before test-user login it checks the actual HTML, JavaScript and CSS against the three reviewed source digests, the login form, readiness and anonymous list denial. A stale bundle stops the check before a write.

The smoke uses two dedicated owners. It checks complete item values on create, read, update and reload. A second valid account must see its own list without the new item. Direct reads and edits by other users must fail. It checks that denied edits preserve the original record, then uploads and reads a bounded private file. Both anonymous and cross-owner reads and uploads must fail. A final authorized read must return the original bytes. Successful authenticated responses must specify `no-store`. The receipt identifies the synthetic item for reviewed cleanup. Login through the interactive browser and persistence across a subsequent release each require separate evidence.

### Check the data layer independently

After the 25 application checks, the protected smoke job reuses the same two dedicated sessions for ten read-only requests to the pinned Supabase project. These requests carry no Vercel credential. The job verifies both identities with Auth and checks one row by its exact synthetic ID without adding an owner filter. The owner must see the final fields, the second user must receive an empty result, and anonymous selection must fail with a PostgreSQL privilege error. It compares the authenticated file bytes with the upload, checks denial for the other owner and the public object URL, then verifies the original row and bytes again. A generic HTTP 400, expired session or transport failure cannot establish isolation.

`access.json` uses `catalog.access.v1`. It contains the digest of the exact `receipt.json` bytes, the uploaded file digest, ten ordered labels with HTTP statuses and times, and a completion timestamp. It contains no session, owner identifier, raw row, response text or object path. Keep both records together. If the direct reads fail, reconcile the existing synthetic item with the operator before any retry. The HTTP observation alone cannot pass the protected pair check. These reads supplement the separate pre-deployment migration review and the disposable PostgreSQL policy tests.

### Check a receipt offline

Use the stamped controller from the approved base, the exact inventory bytes and the previously authenticated build coordinates. `RELEASE_RUN` identifies the release workflow. The independent QA run in the inventory has a separate ID.

```sh
"$C" check-smoke -sha "$CANDIDATE_SHA" -inventory "$REVIEW_FILE" \
  -digest "$RELEASE_INVENTORY" -artifact "$PREBUILT_DIGEST" -run "$RELEASE_RUN" \
  -access "$ACCESS_RECEIPT" < "$SMOKE_RECEIPT"
```

Without `-access` the CLI can inspect the historical application evidence alone and reports `direct_checks` as zero. The protected job requires both files. `consistent` means the receipt structure, order and recorded file digests agree with the supplied pins. The command reads local files only. Authenticate the provider record, operator decision and hosted job separately. The protected workflow performs this check in a separate step without provider secrets. `ValidateCatalogSmoke` also reads historical structural records. `ValidateCatalogReleaseSmoke` requires the current profile and approved inventory. `ImportCatalogBuild` continues to require a provenance verifier.

### Authenticate the release observation

[Import the original staging and smoke ZIPs](../catalog-execution.md#archive-a-protected-staging-check) from the protected run. The controller reads public GitHub metadata without credentials. It accepts only attempt one of a completed manual dispatch on the reviewed integration branch, after source CI. A push that only checked the adapter cannot satisfy these requirements. A changed attempt, self-approval, missing environment, missing job step, expired artifact, different source or changed receipt prevents the record.

The [read-only verifier](../../internal/tracker/catalog_delivery.go) uses GitHub's [workflow approval history](https://docs.github.com/en/rest/actions/workflow-runs#get-the-review-history-for-a-workflow-run) and [artifact digests](https://docs.github.com/en/rest/actions/artifacts#list-workflow-run-artifacts). It retains scoped digests and job IDs without reviewer names or approval comments. It relies on the reviewed job for the [Vercel deployment inspection](https://vercel.com/docs/rest-api/reference/endpoints/deployments/get-a-deployment-by-id-or-url) and Supabase checks. A missing public record blocks archival. No provider credential is requested as a fallback.

The initial project has no known-good rollback mapping. A later rollback requires a separately approved verified historical mapping.

See the official [Go runtime](https://vercel.com/docs/functions/runtimes/go), [CLI deployment options](https://vercel.com/docs/cli/deploy), [Supabase RLS](https://supabase.com/docs/guides/database/postgres/row-level-security) and [Storage access policies](https://supabase.com/docs/guides/storage/security/access-control).
