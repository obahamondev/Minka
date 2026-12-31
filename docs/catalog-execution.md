# CAT-18 operator handoff

CAT-18 is the separate [private catalog workload](specs/catalog-delivery.md). The original [PILOT-42 run](pilot-execution.md) must have two distinct measured turns, an approved design, a reviewed child commit and successful independent build and QA. Only the original operator can admit the catalog. A UI import, screenshot or copied JSON cannot authorize a new model call.

**Expired reviews stop here.** The observed CAT-18 SPEC window closed on 29 December 2026 at 13:56:47 UTC without a decision. Keep the original checkout, both private roots, binding and all artifacts. Only read status. See the [review policy proposal](catalog-renewal-review.md) for the unresolved decision. Nothing in that proposal grants authority to continue this run.

## Check the contract

Use the approved clean checkout for the **catalog**, leaving the original pilot checkout and private state in place. Use a private directory outside any repository. A native macOS build runs the signed CLI in the same read-only structured Answer mode as the pilot. Linux can inspect the contract but cannot supply the native transport.

```sh
umask 077
test -z "$(git status --porcelain)" || exit 1
BASE="$(git rev-parse HEAD)"
OUT="$(mktemp -d)"
C="$OUT/minka-catalog"
STATE="$OUT/catalog-state"
go build -trimpath -buildvcs=true -mod=readonly -o "$C" ./cmd/minka-catalog
"$C" contract
```

Confirm the printed controller SHA equals the reviewed base. The immutable local ticket starts blocked on PILOT-42. Seven infrastructure inputs are trusted and pinned. Four Development outputs are permitted. The command has no hosting, migration or promotion capability. Preserve `OUT` in private operator storage for the life of the review. Do not clean it or reuse it as a repository.

## Admit once

Use the original protected pilot directory, reviewed request and manifest digests, candidate commit, public Actions run and exact attempt. Use the same approved signed CLI digest as PILOT-42. Never pass bearer values. If the original operator explicitly selected a Codex profile, add that same private `-profile` argument only to the three commands that use Codex. The preflight verifies the native client, scoped runtime, account binding, model and included allowance. It starts no turn.

```sh
"$C" prepare -state "$STATE" -base "$BASE" -codex-sha256 "$CLI_PIN" \
  -pilot-state "$PILOT_STATE" -pilot-request "$PILOT_REQUEST" \
  -pilot-manifest "$PILOT_MANIFEST" -pilot-sha "$PILOT_SHA" \
  -pilot-run "$PILOT_RUN" -pilot-attempt "$PILOT_ATTEMPT"
```

Only a matching fresh GitHub check can write the private binding. It binds a single catalog state to this pilot. Keep the returned request digest as `REQUEST`. An ambiguous admission requires operator reconciliation. Do not delete markers or open parallel states. This command will not use an API-key fallback.

## Review and develop

The following shell function preserves the two separate roots for each subsequent command.

```sh
catalog_ticket() {
  operation="$1"
  shift
  "$C" "$operation" -pilot-state "$PILOT_STATE" -state "$STATE" -request "$REQUEST" "$@"
}
catalog_ticket status -summary es
catalog_ticket spec -codex-sha256 "$CLI_PIN"
catalog_ticket inspect
```

After an interruption use `catalog_ticket status -summary en` or `-summary es` on the same pinned checkout. It reads both private journals, checks the parent binding and reports recorded tokens, an applicable UTC deadline and the next safe step. It does not contact providers or send a turn. `reconcile` means a claim has no confirmed result. Stop and reconcile the original attempt. `window_expired` and `budget_exhausted` also stop execution. Missing claim markers with surviving outputs block the read. Never remove files or create a replacement journal to get past these states. CI and deployment stay unverified in this local summary.

Review the 11 files in `$STATE/review`, including all four planned views, the 18 criteria, manual migrations and exact technical scope. Match the manifest SHA-256 and the subject before requesting a human decision. A rejected, changed or expired proposal stops the run. Only after the user explicitly approves that exact review may the operator run these commands with the recorded decision alias.

```sh
catalog_ticket approve -accept "$SUBJECT" -manifest "$MANIFEST" -decision "$DECISION"
catalog_ticket implement -codex-sha256 "$CLI_PIN"
catalog_ticket inspect
```

The two turns share a maximum of 30,000 measured tokens. Development must finish before the earlier of 15 minutes from approval and 30 minutes from SPEC start. A missing reply after a durable claim requires reconciliation. No automatic paid retry is permitted. A complete recorded reply can be reprojected without another turn. Price remains unknown without a billing source.

## Independent checks

Review all 11 files under `$STATE/candidate` without running them on the operator host. The model supplies only `catalog.go` and three files under `public/`. The handler host, private Supabase adapter, migration pair, module, server bootstrap and Vercel configuration are fixed inputs. The structural parser limits review scope and is not an execution sandbox.

Only after source review, a single child of `BASE` may add exactly those regular files under `pilots/CAT-18/` on a new `experimental/cat-18-<unique-id>` branch. No workflow edits, dependency downloads, copied state, mode changes, extra tests or credentials belong in the candidate. Wait for the two isolated Actions jobs on the exact SHA.

```sh
catalog_ticket receipt -sha "$CANDIDATE_SHA" -run "$RUN" -attempt "$ATTEMPT"
```

The receipt checks the hosted workflow, immutable acceptance inputs, source tree, attempts, exact content and job steps. `independent_checks_passed_release_pending` means only build and QA. A separately authenticated release review must verify allowance, project binding, additive schema, owner policies, two disposable user accounts, protected hosting, publication approval and live smoke evidence. No command here performs those steps.

## Review the release inventory

An accepted receipt also creates `$STATE/review-$RUN-$ATTEMPT.json` and reports its `ReleaseInventory` digest. Review the original bytes and follow [the isolated release contract](specs/catalog-vercel-release.md). The read-only `verify-release` command rechecks public Actions against the trusted parent. A protected deployment decision and an independent migration review remain mandatory.

## Read CAT-18 in the private console

Use this read-only path on the original journal host after both tickets pass their independent checks. It never calls Codex, creates a deployment, applies a migration or imports credentials. The web server cannot import a packet for CAT-18.

1. [Import PILOT-42](specs/pilot-import.md) into the owner's local project with the verified Actions run and attempt. Confirm the inspector shows its commit, build and QA links. A pilot still waiting for CI cannot satisfy this dependency.
2. In **Settings**, simulate a **new plan version in the same project**. Since the pilot is pinned to its old plan, submit the change to a [second owner or admin](console.md#changing-a-pinned-project-policy) and wait for approval. Keep the local tracker, `obahamondev/Minka`, the approved model and manual approval. Select the catalog controller's exact `BASE` as the base commit, `go` as build and `vercel` as target. Record the new `plan.digest` as `POLICY`. This pins where the observation belongs. The older pilot keeps its own plan.
3. Use the clean catalog controller checkout and the private directories from the operator handoff. Build outside the repository with CGO and VCS stamping enabled. Supply the catalog request, approved manifest, inventory digest and CI coordinates, keeping the original pilot directory as `PILOT_STATE`. `W`, `P`, `OWNER` and `CONSOLE` are the same as for the pilot.

```sh
test -z "$(git status --porcelain)" || exit 1
test "$(git rev-parse HEAD)" = "$BASE" || exit 1
CGO_ENABLED=1 go build -mod=readonly -buildvcs=true -trimpath \
  -o "$OUT/minka-import-pilot" ./cmd/minka-import-pilot
"$OUT/minka-import-pilot" -console "$CONSOLE" -workspace "$W" -project "$P" \
  -owner "$OWNER" -policy "$POLICY" -state "$PILOT_STATE" -catalog-state "$STATE" \
  -request "$REQUEST" -manifest "$MANIFEST" -inventory "$RELEASE_INVENTORY" \
  -sha "$CANDIDATE_SHA" -run "$RUN" -attempt "$ATTEMPT"
```

The importer reopens both journals, checks the human decision and exact manifest, regenerates the design, checks the eleven candidate files and rereads the public CI results. It checks the owner, scope, plan and prerequisite before the network read and again inside the write transaction. The first accepted observation writes revision one and emits scoped events. An exact replay returns `changed=false` without advancing the sequence. There is no replacement endpoint. Back up the stopped control plane before upgrading. Schema 5 adds a catalog table referencing the existing pilot and preserves previous revisions.

The board and Knowledge show the protected four-part review. The inspector links the two jobs and shows measured turn usage, the prerequisite receipt and the release inventory digest. `independent_checks_passed_release_pending` covers only source checks. Neither job proves staging acceptance, a migration or an HTTP smoke test. No deployment URL is inferred. A missing grant, journal, review, matching plan or hosted check blocks the import.

## Archive a protected staging check

A completed CAT-18 observation can acquire a separate staging record. This is a read-only handoff from [the protected release workflow](specs/catalog-vercel-release.md). It requires an approved release, authorized migration and independent smoke run that have already finished. There is no deploy, rerun, credential or promotion option on this command.

Use the original journal host and the clean controller revision used by the release. The candidate run and release run must be different. Keep the exact prebuilt tar digest from the release review. Before GitHub's retention period ends, download the original `catalog-stage-<run>-1` and `catalog-smoke-<run>-1` ZIP files through an authorized account. Keep them unopened and unmodified in a private 0700 folder outside the repository, each with mode 0600. The large prebuilt archive is unnecessary.

```sh
"$OUT/minka-import-pilot" -console "$CONSOLE" -workspace "$W" -project "$P" \
  -owner "$OWNER" -policy "$POLICY" -state "$PILOT_STATE" -catalog-state "$STATE" \
  -request "$REQUEST" -manifest "$MANIFEST" -inventory "$RELEASE_INVENTORY" \
  -sha "$CANDIDATE_SHA" -run "$RUN" -attempt "$ATTEMPT" \
  -release-run "$RELEASE_RUN" -prebuilt-digest "$PREBUILT_DIGEST" \
  -stage-zip "$STAGE_ZIP" -smoke-zip "$SMOKE_ZIP"
```

The same arguments work after `minka import-pilot` in the operator kit at the matching revision. The verifier checks the exact approved source inventory, two protected environment decisions, four ordered jobs, reviewed workflow inputs, both ZIP digests and sizes, the staged provider record, 25 HTTP checks and ten private-access checks. It rechecks the run before writing to the existing project. If a delivery input is present, an incomplete or stale proof aborts the import. Never repeat a deployment to recover an expired download.

The authenticated inspector shows the historical URL, deployment ID, target, readiness timestamp, smoke completion time, check counts, hashes and workflow link. The state `staged_smoke_verified` records only the isolated deployment observed at that time. Traffic remained unpromoted. An operator must check current availability and authorization separately. A previously recorded stage remains visible on a later source-only replay. A different receipt cannot replace that observation. Back up the stopped controller before upgrading to SQLite schema 7.
