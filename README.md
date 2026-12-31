<picture>
  <img src="docs/minka-cover.svg" width="1200" alt="Minka. From ticket to verified evidence.">
</picture>

# Minka

**[Run Minka on Apple Silicon · EN / ES](desktop/START.md)** · [90-second recorded review](docs/start.md) · [Project portfolio](https://oscarbahamonde.com/en/projects/minka)

[Six-minute engineering walkthrough](docs/review-walkthrough.md) · [Build the offline reading copy from a verified Chrome run](docs/review-walkthrough.md#rebuild-the-reading-copy)

Minka connects a ticket to the design a reviewer approved, the code revision that implements it and the independent checks that ran on that revision. The Go control plane persists work, approvals and attempts across restarts. Codex is the first agent runtime.

A local readiness probe needs an answer it can trust. In [PILOT-42](docs/pilot-evidence.md), two separate model turns produced a design and a Go implementation. A person approved the exact design manifest. GitHub Actions built [the candidate](https://github.com/obahamondev/Minka/commit/719783c0b4fab3e9a6ee652e5aeddeba8118e1f4) and [checked all three criteria](https://github.com/obahamondev/Minka/actions/runs/52530045557/attempts/1). The receipt records **1,373 tokens**. Pricing and deployment remain unverified.

| What to explore | What the evidence covers |
| --- | --- |
| [Run a new local ticket](#run-a-new-local-ticket) | Two synthetic roles, a source revision, a reviewed template, a Git commit, real Go build and QA, a temporary loopback service and a verified stop. |
| [Portable execution](docs/pilot-evidence.md) | Recorded real SPEC and Development on macOS. The read-only viewer opens offline and demonstrates rejection of altered evidence. |
| [Private console](docs/console-ui.md) | A bilingual Go/Nuxt console, seven-stage map, Kanban, ticket inspector, scoped review and approval inbox. [Browser evidence](docs/evidence/README.md) uses synthetic projects and accounts. |
| [Template exercise](docs/demo.es.md) | A separate reproducible local code generator, build and tests. [Case study](docs/case-study.md) · [PDF](docs/Minka-case-study.pdf) · [Receipt](docs/sample/receipt.json) |

**Review candidate.** The service queues new work with execution disabled by default. [Login and tracker grants](docs/provider-setup.md), [strict Linux isolation](docs/specs/worker.md), the [disabled admission review](docs/specs/handoff-review.md) and [catalog release](docs/catalog-execution.md) have independent gates. No production service is claimed.

[Production gates and recovery](docs/production-handoff.md) · [Acceptance map](docs/acceptance.md) · [Comparison with Symphony and Archon](docs/comparison.md) · [Scale measurements](docs/console-ui.md#performance-at-1000-tickets) · [Architecture](#architecture) · [Instalación, operación y recuperación](docs/operations.es.md) · [Project by Oscar Bahamonde](https://oscarbahamonde.com)

## Run a new local ticket

On macOS 14 or newer with Apple Silicon and Git, run this from the verified, extracted personal Mac package. No account or tunnel is required.

```sh
bash Start.command --fresh
```

1. Choose **Sources → GitHub Issues** and connect the synthetic reader. Preview the sample and confirm it once. A direct local request, Jira and Linear examples are also available.
2. Press **⌘2** for the reviewer. Inspect the design, exact revision and three acceptance cases before deciding. Compare the generated diff with the build and QA commit. **Delivery** compares the ARM64 check image and the separate HTTP service image with their own archived CI results. An edited endpoint or response needs a new scan and run.
3. Authorize one local launch separately. Inspect HTTP 200, 405 and 404, roll back, then choose **Delivery → Local evidence → Verify receipt**. Download the event log. It records the source, decisions, commit, tests, artifact, checks and closure. For the [AWS review](infra/cdk/REVIEW.md) choose **Delivery → AWS plan → Verify plans offline**. Compare both templates, switch to Service and check the handler, binary and digest under **Service identity and health**. The isolated HTTP probe and a local rollback do not verify an AWS rollout. Save the review alongside the event log for the same ticket version.

Press **⌘1** to return to the creator and **⌘Q** to stop. Use `bash Start.command` without flags for a persistent private SQLite workspace. [Rehearsal, verification and cleanup](desktop/START.md) · [Acceptance cases](docs/specs/local-operator.md).

For the source version, start from a clean checkout on the target Mac with Xcode command-line tools, Node 24, the locked Go modules and the [official Go 1.26.12 Darwin ARM64 archive](https://go.dev/dl/). Set `GO_ARCHIVE` to the absolute path of that archive. The build checks its pinned SHA-256, signs locally and emits a private operator ZIP. No Apple notarization is implied. Without an independently verified qualification bundle, the app displays local checks only.

```sh
go mod download && go mod verify
(cd frontend && npm ci --ignore-scripts --no-audit --no-fund && npm run build)
out="$(mktemp -d)"
bash desktop/build.sh "$out" "$GO_ARCHIVE"
bash "$out"/Minka-Mac-*/Start.command --check
```

Try the [ticket-to-delivery rehearsal](docs/delivery-rehearsal.md). A synthetic ticket goes through two local roles, a real Go build, independent QA, a private HTTP service and a verified stop. The same service archive then exercises five in-memory ECR and ECS paths. The inspector and CLI verify the same receipt. Cloud delivery stays disabled.

The [local profile](docs/specs/local-execution.md) has no provider credentials or model calls. Both sessions are controlled by one operator. Live tracker authorization belongs to the [authenticated console](docs/provider-setup.md). The historical portable pilot and strict worker have distinct trust boundaries.

## Inspect a proposed design

The [CAT-17 source](testdata/catalog-design.json) is a single synthetic architect answer. Minka derives the technical spec, functional brief, directed architecture and ER summary from it. There is no second model call. The [review guide](docs/specs/design-artifacts.md) describes how the reader and approval bind to a revision.

[Architecture](docs/sample/catalog/architecture.svg) · [Data model](docs/sample/catalog/data-model.svg) · [Functional overview](docs/sample/catalog/functional.md) · [Technical spec](docs/sample/catalog/spec.md) · [Manifest](docs/sample/catalog/review-manifest.json)

## Launch the private console

On Linux with Go 1.26.12, CGO, a C compiler, jq, readelf and Node 24, start from a clean checkout. For native macOS use the [native installation and smoke check](docs/console-ui.md#private-native-install-on-macos).

```sh
go mod download
go mod verify
(cd frontend && npm ci --ignore-scripts --no-audit --no-fund && npm run build)
bash ci/prepare-operator.sh
go run ci/check-console.go -require-ui -operator ./bin/minka
```

The smoke program runs the packaged executable outside the source tree. It verifies TLS, the exact embedded UI, one durable local admission, ten artifact hashes, SSE resume and logout. It restores an isolated copy, rejects the earlier cookie and certificate, and checks that the ticket and design are unchanged. A local password session cannot generate a provider callback receipt. It deletes its private temporary state on exit. For persistent use, [create a private owner](docs/console.md#persistent-local-account) and run `./bin/minka serve`. Add `-open-browser` to launch the local system browser. Verify the server certificate first. No user registration, account linking, issue writing or agent execution is enabled implicitly. The operator supervisor remains a [separate Linux service](docs/specs/worker.md#installing-the-linux-supervisor).

For a private Linux AMD64 handoff, [build the offline kit](docs/operator-kit.es.md) with `bash ci/package-operator.sh` from a clean checkout after installing the locked Go and frontend dependencies. The [activity endpoint](docs/console.md#inspect-recorded-activity) returns recorded state changes, attempts and the source of usage data.

Prepare [registration metadata](docs/provider-setup.md) with `minka access-check -form -origin "$ORIGIN" > registration.html` in a private directory. The form works offline. Use [service-check, private HTTP observations and snapshot recovery](docs/operations.es.md#smoke-de-la-consola-de-admisión) for an approved intake installation. The operator can correlate scoped login and issue acknowledgements with `minka access-evidence`. Live acceptance still needs the independent provider record.

## Development evidence

### Verify an integration run

A product push has its own workflow. Its two jobs verify the Go sources, the catalog policies on disposable PostgreSQL, the controller round trip over TLS and the nested AWS SDK contracts with in-memory responses. The browser and native macOS jobs have separate run IDs. The [packaging guide](docs/operator-kit.es.md#adjuntar-comprobantes-de-github) describes how to attach verified receipts to the private kit.

```sh
SHA="$(git rev-parse HEAD)"
BRANCH=codex/readiness-review
go build -buildvcs=true -trimpath -o bin/minka ./cmd/minka
./bin/minka ci -suite integration -branch "$BRANCH" -repo obahamondev/Minka -sha "$SHA" -run "$RUN_INTEGRATION"
./bin/minka ci -suite browser -branch "$BRANCH" -repo obahamondev/Minka -sha "$SHA" -run "$RUN_BROWSER"
./bin/minka ci -suite macos -branch "$BRANCH" -repo obahamondev/Minka -sha "$SHA" -run "$RUN_MACOS"
./bin/minka ci -suite qualification -branch "$BRANCH" -repo obahamondev/Minka -sha "$SHA" -run "$RUN_QUALIFICATION"
```

Use successful push runs on `codex/readiness-review` for the same exact commit. Historical `codex/product-integration` checks cover the first three suites. [Qualification](docs/specs/ci.md#production-closure-checks-on-the-review-branch) covers race detection, two independent builds, the local container scan and offline template comparison. Each profile checks the latest attempt before and after inspecting job IDs, required steps and the workflow files embedded in the executable. Public API rate limits and unavailable jobs stop verification. There is no automatic retry or fallback to a different commit. These receipts cannot authorize a model turn, a candidate release or a merge.

### Verify the original development run

The [development job for ab685be](https://github.com/obahamondev/Minka/actions/runs/52451020334/job/162256898936) passed eight required checks in 203 seconds. It covered the Go suite, SQLite and TLS PostgreSQL, offline CDK synthesis, the operator image, container isolation, a signed-out App Server handshake and the check that CI has no model session. The [caller](.github/workflows/development.yml) reads repository contents and cannot publish a release. The receipt covers that exact source commit. To inspect the public result through the CLI, run the following from a Linux checkout with Go 1.26.12, Git and a C compiler.

```sh
go build -trimpath -o minka ./cmd/minka
./minka version
./minka ci -protocol -repo obahamondev/Minka -run 52451020334 -sha ab685bea5e39d22ad2c381669f2ca7519b58fd4a
```

## Prepare a supervised Codex ticket

```sh
./minka codex prepare -ticket testdata/model-pilot.json
./minka doctor -json
```

PILOT-42 asks for `GET /ready` and a JSON status of `ready`. Preparation runs the local contract and triage checks, pins three HTTP cases and returns a request digest. It starts zero turns. A failed readiness check is expected without an isolated operator installation. Follow the [worker guide](docs/specs/worker.md) for authorization, manual spec review and the independent `codex receipt` check. A valid receipt requires a sealed architect session and a separate developer session plus a real build and QA report on the same candidate.

After both pilot sessions finish, `minka import-pilot -h` lists the [operator-only import options](docs/specs/pilot-import.md). The command rechecks the approved revision and its manifest against the embedded ticket, then records the observation in the authorized project. A portable observation cannot unlock a strict Linux worker. Cross-host transfer requires a verified candidate receipt.

## Run the four-step template example

Use Linux, Go 1.26, Git at `/usr/bin/git` and a C compiler for SQLite. Run from the checkout root. On first use, Go downloads the pinned controller dependencies.

```sh
go mod download
go mod verify
go run ./cmd/minka validate
go run ./cmd/minka demo -ticket testdata/health.json -out demo-output
cat demo-output/spec.md
cat demo-output/candidate.patch
cat demo-output/receipt.json
sha256sum demo-output/service
```

Choose a new output directory for each demo. The controller refuses to replace an existing one.

1. **Specify.** SAMPLE-17 produces a Markdown specification, architecture, acceptance criteria and a delivery plan.
2. **Develop.** A deterministic template generates a standalone Go service. Its local Git branch starts from an empty module. The candidate records the real base and head commits, file and patch hashes.
3. **Build.** Go compiles the candidate to `service` with dependency downloads disabled. The receipt includes the binary digest and process result.
4. **Test.** Go runs independent HTTP assertions against the generated handler. GET /healthz must return 200 with JSON status ok, POST must return 405 and an unknown path must return 404. Each required test must report a pass. Inspect `test.log` for the JSON events.

The example accepts a bounded requirement of the form `GET /ready returns 200 with a JSON status of healthy`. Edit the sample description and advance both `revision` and `updated_at` to try another route. Arbitrary prose, repository code and shell commands are outside the generator's input language. The result is **fixture_verified**. Compilation and tests run locally. The template stands in for an agent. No release, cloud, model or live tracker is involved.

[Example specification](docs/sample/spec.md) · [Generated source](docs/sample/main.go.txt) · [Local receipt](docs/sample/receipt.json) · [Verification map](docs/acceptance.md)

## Review an architecture without executing it

```sh
./minka plan -workspace example -ticket testdata/catalog-ticket.json \
  -design testdata/catalog-design.json -policy testdata/catalog-policy.json -out catalog-plan
cat catalog-plan/spec.md
cat catalog-plan/delivery-plan.json
```

The catalog example validates a proposed Go service, a managed PostgreSQL migration and explicit criteria. Open `catalog-plan/review.html` or `review.es.html` from the extracted folder. The manifest binds the ticket revision, policy, source answer and ten derived or canonical artifacts. The CLI reports `authorized=false`. A local document alone grants no development or release permission.

## Codex readiness

```sh
go run ./cmd/minka validate -workflow workflows/codex-pilot.yaml
go run ./cmd/minka doctor -json
go test -v ./internal/codexpilot -run TestTwoRoleProtocol
```

The first command checks the two-turn graph. The second probes Linux namespace support and exits with an error if isolation is unavailable. The third uses a scripted peer to check scope, approval, SQLite recovery and candidate identity without a model. The [Codex integration](docs/specs/runtime.md) requires an authorized isolated worker for both role sessions and an independent Go checker. A host login does not confer worker access. See the [portable Linux worker guide](docs/specs/worker.md) for the explicit `codex run` and `codex approve` commands, isolation requirements and the operator supervisor protocol.

## Check a project

```sh
./minka project -config testdata/project-preview.json -workflow workflows/project-preview.yaml
```

This checks six role schemas, review and destination policies and budget bounds without external requests. Read [project composition](docs/specs/project.md) for the operator interfaces and explicit permissions.

## Architecture

Codex is the initial agent target. GitHub Issues, GitHub pull requests and Actions are the default collaboration path. For AWS projects, prefer Docker and ECR, with infrastructure reviewed in CDK. Vercel and Supabase are alternatives when selected in the project architecture. The core uses typed interfaces. SQLite is the local default. A verified, quiescent snapshot can be moved to a dedicated TLS PostgreSQL database. Both backends use a single controller slot and local immutable files.

For hosted installations, prefer GitHub OIDC and AWS Secrets Manager, immutable S3 artifacts, and OpenTelemetry signals for CloudWatch. These are design choices. They do not enable paid services or create infrastructure. See [architecture decisions](docs/specs/decisions.md) for scope and trust boundaries.

See [tracker bindings](docs/specs/trackers.md), [reusable GitHub Actions jobs](docs/specs/ci.md) and [experimental destinations](docs/specs/destinations.md) for setup and verification limits.

## Resume the seven-phase fixture

```sh
go build -o minka ./cmd/minka
./minka run -auto
./minka run -auto                  # verify the existing result
./minka run -state .minka/manual  # stops at the specification gate
```

The durable path creates SQLite state and a private content store. Read the `run_id` and `wait.Subject` from the JSON summary. To approve the exact fixture specification, substitute those two values below. A later merge gate has its own subject.

```sh
./minka show -state .minka/manual -id "$RUN" -node spec -file spec.md
./minka approve -state .minka/manual -id "$RUN" -subject "$SUBJECT"
./minka resume -state .minka/manual -id "$RUN"
./minka events -state .minka/manual -id "$RUN"
```

Each fixture role uses a distinct local session ID. Usage turns are logical reservations in these runs, with zero provider calls. The fixture creates separate working copies of the trusted sample template for QA and build, hashes the real executable, then uses deterministic CI, merge and staging doubles. The final verification checks receipt identity and simulated smoke evidence. It does not contact a hosted target.

Use a separate state directory per scenario. The first accepted revision pins the workflow, policy and scenario. New invocations never silently reconfigure that revision.

| Scenario | Demonstration |
| --- | --- |
| `-scenario qa-red-once -auto` | A wrong response fails actual Go tests. A new candidate is checked against the original specification. |
| `-scenario ci-red -auto` | Failed CI prevents the merge and release build. |
| `-scenario ci-wait -auto` | A persisted wait releases capacity. Use `wake -source fixture-ci -id "$RUN" -subject "$SUBJECT"`, then `resume -auto -id "$RUN"` with the same state directory. |
| `-scenario unknown-deploy -auto` | The fixture stores an external receipt but simulates a lost acknowledgement. Use `inspect -id "$RUN"` before `resume -auto -id "$RUN"`. |
| `-scenario smoke-fail -auto` | Failed simulated health blocks completion. |
| `-scenario investigate`, `split`, `needs_input`, `reject`, `duplicate`, `quota` | Alternate routing without a feature release. |

Use `list` to find run IDs, `tick` to advance at most one eligible fixture node, `report` for timing and attempts and `trace` for OpenTelemetry JSON. `audit` verifies manifests and durable records. `recover` performs one bounded pass without starting an agent. `backup -out NEW_DIR` produces a sealed snapshot. Verify its trusted receipt and restore it to a new operational directory. Supply the same `-state DIR` to each command. For the split example, resume the `handler` child, then the dependent `verify` child, and finally the parent with `-auto`. The parent requires both verified outputs.

Run `go test ./...` for the local suite. PostgreSQL integration is opt-in and requires an isolated, empty test database with TLS verification. Never point test configuration at a production store.
