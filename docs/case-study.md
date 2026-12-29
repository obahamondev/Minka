<picture>
  <source media="(prefers-color-scheme: dark)" srcset="../assets/brand/svg/lockup-dark.svg">
  <img src="../assets/brand/svg/lockup-light.svg" width="247" height="64" alt="Minka">
</picture>

# Which commit passed QA?

A developer changes a service after a test passes. An operator sees a green check. How can they tell whether that check covers the code they are about to ship?

Minka is a Go controller that records the identity of the work at each step. This case study follows a small HTTP ticket, inspects a separate recovery exercise and links to a hosted check of the controller. **The generator is a local template. Git, the Go compiler and the HTTP tests ran locally. No model generated this candidate and no service was deployed.**

[Presentation PDF](Minka-case-study.pdf) · [Original run receipt](sample/receipt.json) · [Hosted job](https://github.com/obahamondev/Minka/actions/runs/52438790128/job/162216390643) · [Guía en español](demo.es.md)

## 1. Start with a testable requirement

[The ticket](../testdata/health.json) asks for `GET /healthz` to return a JSON status of `ok`. The [contract](../internal/pilot/plan.go) restricts input to a small grammar and adds two negative cases. Unsupported text needs clarification. The controller generates the [handler](sample/main.go.txt) and the acceptance tests separately from the [specification](sample/spec.md).

| Criterion | HTTP request | Expected result | Required Go test |
|---|---|---|---|
| AC-01 | `GET /healthz` | 200 · `application/json` · `{"status":"ok"}` | `TestReadiness` |
| AC-02 | `POST /healthz` | 405 | `TestMethod` |
| AC-03 | `GET /healthz/missing` | 404 | `TestUnknown` |

The tests use Go's `httptest` recorder against the handler. They check response semantics in process. A public network endpoint, downstream dependencies and deployment health remain outside this result.

## 2. Follow the same candidate through build and QA

The [runner](../internal/pilot/runner.go) records a Git commit in the generated service's own repository. It checks the head and source bytes before compiling and again before testing. It rejects missing, skipped, duplicate or failed acceptance checks.

| Recorded observation for SAMPLE-17 | Value |
|---|---|
| Local candidate, build and QA | `431dff1773ff8d991c3494966511c099733a6c0e` |
| Build · Go 1.26.12 | Exit 0 · 7.389 s |
| QA · Go 1.26.12 | Exit 0 · 3 passed · 3.622 s |
| Controller result | `fixture_verified` |

These timings describe one run. The candidate SHA belongs to the generated module. The controller's GitHub commit appears in section 4.

**Inspect the saved evidence without executing generated code.** From the repository root with `jq` and GNU coreutils, compare the saved source bytes to the receipt and check all three identities.

```sh
(
  set -eu
  receipt=docs/sample/receipt.json
  source_hash=$(sha256sum docs/sample/main.go.txt | cut -d' ' -f1)
  jq -e --arg hash "sha256:$source_hash" '
    .Mode == "local-template" and .Result == "fixture_verified" and
    .Candidate.Files["main.go"] == $hash and
    .Candidate.Head == .Build.SHA and .Candidate.Head == .QA.SHA and
    .Build.Exit == 0 and .QA.Exit == 0 and .QA.Passed == 3
  ' "$receipt"
)
```

A result of `true` confirms the saved files agree. The receipt is a record of the run. Rebuilding provides fresh evidence for a local environment.

## 3. Keep progress across an interruption

The durable controller has a separate execution path. [LOCAL-41](sample/recovery.json) is a synthetic intake-only ticket. The operator took a sealed SQLite snapshot and restored it into a different directory. Both audits recorded the same run, version 3, three events, one attempt, one manifest and no pending effects. Work remained queued. This exercise covers an intake checkpoint only.

- **Commit together.** The [store](../internal/store/db.go#L192-L227) records state changes, the event ledger and outgoing work in a transaction.
- **Reject stale work.** [Leases](../internal/store/lease.go) carry an epoch. A late worker cannot complete work after another claim takes over.
- **Resolve ambiguity.** When an external action may have succeeded, the [controller](../internal/engine/delivery.go) inspects the result before deciding what to do next. External delivery in these scenarios uses test doubles.
- **Bound concurrency.** SQLite and the TLS PostgreSQL path currently support a single controller slot. See the [backup and recovery guide](operations.es.md).

## 4. Check the controller itself

[GitHub Actions run 52438790128](https://github.com/obahamondev/Minka/actions/runs/52438790128/job/162216390643) passed all eight required checks in 230 seconds for [controller commit 5d10924](https://github.com/obahamondev/Minka/commit/5d109241b57b816f23355c9eed58767d2911c85f). The [saved CI receipt](sample/ci.json) identifies the attempt, job and required steps. The [caller](../.github/workflows/development.yml) grants read-only access to repository contents.

The run included database checks, offline infrastructure synthesis, container isolation and a signed-out Codex App Server handshake. The protocol check started zero model turns. This CI record applies to the linked commit, independently of later documentation or brand changes.

## Reproduce the local example

Use a clean Linux checkout with Go 1.26.12, Git at `/usr/bin/git`, a C compiler for SQLite, `jq` and initial Go module access. This sequence checks out the exact controller source from the hosted job. Run it in a new directory.

```sh
(
  set -eu
  git clone --branch codex/core-fixture --single-branch https://github.com/obahamondev/Minka.git
  cd Minka
  git switch --detach 5d109241b57b816f23355c9eed58767d2911c85f
  export GOTOOLCHAIN=local
  go mod download
  go mod verify
  go build -mod=readonly -trimpath -o minka ./cmd/minka
  work=$(mktemp -d)
  out="$work/sample"
  ./minka demo -ticket testdata/health.json -out "$out"
  cat "$out/spec.md" "$out/candidate.patch"
  jq '{Mode, Result, head: .Candidate.Head, Build, QA, Binary}' "$out/receipt.json"
  printf '%s  %s\n' "$(jq -er '.Binary | sub("^sha256:"; "")' "$out/receipt.json")" "$out/service" | sha256sum -c -
  printf 'Saved run directory  %s\n' "$out"
)
```

Compare the executable to its own receipt. Toolchain and platform can change binary digests. The [CLI guide](../README.md) also covers manual approval, retry, inspection of uncertain effects and a read-only check of the public CI record.

## What remains open

[PILOT-42](../testdata/model-pilot.json) is a separate request for `GET /ready`. It has a prepared contract and zero verified model turns. It requires an [isolated supervisor](specs/worker.md), authorization for the requested model, human review of the exact spec, two distinct sessions and independent build and QA evidence for one candidate. The [console](specs/ui.md) is specified. The live model workflow, operator UI and cloud delivery remain unverified. No production traffic or customer data were used.

[Full acceptance matrix](acceptance.md) · [Source and architecture](../README.md#architecture)
