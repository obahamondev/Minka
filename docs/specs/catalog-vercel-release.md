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

The independent HTTP smoke records status, body digest and time, without tokens or response bodies. It checks the HTML, readiness, owner list/create/read/update/reload, valid second-owner list without the item, denied anonymous writes, denied second-owner reads and updates, persistence after denial, a bounded private upload and byte-identical read, and forbidden anonymous or cross-owner file reads. A failed login cannot count as proof of ownership isolation. The synthetic item is identified for reviewed cleanup. Interactive browser checks and direct database and Storage checks are separate.

`ImportCatalogBuild` requires an authenticated provenance verifier. `ValidateCatalogSmoke` validates structure and ordering. Authenticate the actual provider and CI evidence before release decisions. The initial project has no known-good rollback mapping. A later rollback requires a separately approved verified historical mapping.

See the official [Go runtime](https://vercel.com/docs/functions/runtimes/go), [CLI deployment options](https://vercel.com/docs/cli/deploy), [Supabase RLS](https://supabase.com/docs/guides/database/postgres/row-level-security) and [Storage access policies](https://supabase.com/docs/guides/storage/security/access-control).
