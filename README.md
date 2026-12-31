<picture>
  <img src="docs/minka-cover.svg" width="1280" alt="Minka — AI-native software factory. From intent to evidence.">
</picture>

# Minka

**An AI-native software factory for reviewable, traceable software delivery.**

Minka is a Codex-first orchestration platform that turns a work item into a versioned specification, an approved implementation, and independently verified evidence. It is designed around a simple principle: generating code is no longer the hard part. Delivering it reliably, with clear accountability, is.

[Reviewed native app source](https://github.com/obahamondev/Minka/tree/920e086dbb33017bcfbeeebf210300b34609f583) · [CD rehearsal](https://github.com/obahamondev/Minka/blob/cf5a111246d4a01a5504dee5b1fe58cf1d5f67d2/docs/delivery-rehearsal.md) · [CD image qualification](https://github.com/obahamondev/Minka/actions/runs/53034580195/job/164218972524) · [Reviewed engineering branch](https://github.com/obahamondev/Minka/tree/codex/readiness-review) · [Real agent pilot](https://github.com/obahamondev/Minka/actions/runs/52530045557/attempts/1) · [ARM64 service qualification](https://github.com/obahamondev/Minka/actions/runs/52990685487/attempts/1) · [Español](#español)

## One work item. An auditable lifecycle.

```mermaid
flowchart LR
    A[Intake] --> B[Versioned SPEC]
    B --> C{Human review}
    C -->|Approved exact revision| D[Development]
    C -->|Rejected| B
    D --> E[Immutable candidate]
    E --> F[Independent build]
    E --> G[Independent QA]
    F --> H{Evidence gate}
    G --> H
    H -->|Qualified and authorized| I[Package / target release]
    H -->|Failed| B
```

- **Spec-first engineering:** derive a functional brief, technical specification, architecture and acceptance criteria from a structured design; preserve the reviewed revision and artifact manifest.
- **Durable orchestration:** Go control plane, persistent workflow state, scoped tickets, queues, attempts, recovery and event history.
- **Explicit human governance:** review and release authorization are distinct decisions bound to exact versions. A rejected specification cannot authorize development.
- **Independent verification:** build and QA evaluate the same candidate commit; artifacts carry cryptographic identities rather than model-generated assertions of success.
- **Operator experience:** bilingual desktop-oriented console, lifecycle timeline, Kanban, inspector, code, tests, delivery evidence, audit events and approval inbox.
- **Target-aware delivery:** qualified OCI images, reviewable AWS CDK plans, and evidence-bound release transitions including safe first-use compensation and rollback. Cloud execution requires separate authorization and credentials.

## Evidence, not just assertions

| Scope | What was verified |
| --- | --- |
| **Real agent execution** | PILOT-42: two real model turns (612 SPEC + 761 development = **1,373 observed tokens**), explicit human review, [exact candidate](https://github.com/obahamondev/Minka/commit/719783c0b4fab3e9a6ee652e5aeddeba8118e1f4), [independent build and 3/3 QA](https://github.com/obahamondev/Minka/actions/runs/52530045557/attempts/1). |
| **Controller and native source** | [Pinned implementation](https://github.com/obahamondev/Minka/tree/920e086dbb33017bcfbeeebf210300b34609f583): [Go/PostgreSQL](https://github.com/obahamondev/Minka/actions/runs/53014121401), [Chrome](https://github.com/obahamondev/Minka/actions/runs/53014121144), [qualification](https://github.com/obahamondev/Minka/actions/runs/53014121150), and [native macOS](https://github.com/obahamondev/Minka/actions/runs/53014121432) passed. |
| **ARM64 service artifact** | [Independent GitHub Actions qualification](https://github.com/obahamondev/Minka/actions/runs/52990685487/attempts/1): two reproducible builds, digest-bound OCI image, SBOM, zero Trivy findings in the qualifying scan, isolated live HTTP checks (200/405/404), verified stop. Synthetic LAB-1; not a cloud deployment. |
| **Native desktop** | Apple Silicon `.app` installed and tested on macOS M2 (equivalent source tree to the published revision): **93 local rehearsal checks**, native window and icon, interactive SPEC architecture diagrams, independent QA, loopback release, rollback, quit/relaunch and persistence. Local signing only; no Apple notarization or external distribution assertion. [Desktop guide](https://github.com/obahamondev/Minka/blob/920e086dbb33017bcfbeeebf210300b34609f583/desktop/app/README.md). |
| **Integrated CD rehearsal** | [Pinned source and runnable guide](https://github.com/obahamondev/Minka/blob/cf5a111246d4a01a5504dee5b1fe58cf1d5f67d2/docs/delivery-rehearsal.md): real local build, 3/3 QA, HTTPS checks and restart; five ECR/ECS lifecycle scenarios against an in-memory test transport, including recovery and rollback. Zero AWS requests; separate qualification for the exact new SERVICE shown below. |
| **CD Review on macOS** | Separate local Apple Silicon app built from the CD source with an isolated packaging variant; 96 native checks including SPEC review, 3/3 QA, local rollout and rollback, bilingual inspector and receipt download. Locally signed, not notarized. |
| **CD SERVICE qualification** | [Independent Linux ARM64 job](https://github.com/obahamondev/Minka/actions/runs/53034580195/job/164218972524) reproduced exact SERVICE manifest `45182c640455…` and passed isolated HTTP 200/405/404 and shutdown; current Trivy scan found zero vulnerabilities or secrets, original CycloneDX inventory retained. Qualification is not release authorization. |
| **AWS** | CDK contract and offline plan checks plus historical AWS identity and registry preflight. Registry creation, image push and ECS rollout have not yet been executed. |

The real model pilot, deterministic local exercise, artifact qualification and prospective cloud deployment are separate evidence categories. No production customer workload, production ROI, blanket model quality benchmark or production deployment is claimed.

## Console

<a href="https://github.com/obahamondev/Minka/blob/129ffa13dc6d2d6b92c60a63afeadb198b599894/docs/evidence/README.md">
  <img src="https://raw.githubusercontent.com/obahamondev/Minka/129ffa13dc6d2d6b92c60a63afeadb198b599894/docs/evidence/minka-overview.png" width="1000" alt="Captured Minka console session showing the lifecycle view and a synthetic local ticket">
</a>

*Earlier captured console session, using synthetic tickets. See the current implementation branch for the latest work.*

## Architecture

| Layer | Technology / responsibility |
| --- | --- |
| Desktop / console | macOS Apple Silicon native candidate; Go/Nuxt/TypeScript bilingual console |
| Control plane | Go, typed role and workflow contracts, durable events and SSE |
| State | SQLite local workspace; isolated PostgreSQL integration |
| Agent runtime | Codex-first, explicitly admitted sessions with scoped permissions |
| Ticket intake | GitHub Issues, Jira and Linear adapter boundaries; local samples are identified as synthetic |
| Verification | GitHub Actions, independently checked candidate revisions, OCI/SBOM/scanning |
| Cloud design | AWS CDK/ECR/ECS target; deployment authorization and protected publisher are separate gates |

[Architecture and decisions](https://github.com/obahamondev/Minka/tree/5da44069ec4a4af7a91567c0923d7789ddf9b65a/docs/specs) · [Acceptance map](https://github.com/obahamondev/Minka/blob/5da44069ec4a4af7a91567c0923d7789ddf9b65a/docs/acceptance.md) · [AWS review](https://github.com/obahamondev/Minka/blob/5da44069ec4a4af7a91567c0923d7789ddf9b65a/infra/cdk/REVIEW.md)

## Explore the code

This repository's default branch is the project overview. Reviewed implementation and experimentation branches contain separate development histories. Start with the [exact verified native source revision](https://github.com/obahamondev/Minka/tree/920e086dbb33017bcfbeeebf210300b34609f583), rather than assuming every experimental commit has been merged into `main`.

```sh
git clone https://github.com/obahamondev/Minka.git
cd Minka
git checkout 920e086dbb33017bcfbeeebf210300b34609f583
```

[Native macOS app and build instructions](https://github.com/obahamondev/Minka/blob/920e086dbb33017bcfbeeebf210300b34609f583/desktop/app/README.md) · [Demo walkthrough](https://github.com/obahamondev/Minka/blob/5da44069ec4a4af7a91567c0923d7789ddf9b65a/docs/review-walkthrough.md) · [Production gates and recovery](https://github.com/obahamondev/Minka/blob/5da44069ec4a4af7a91567c0923d7789ddf9b65a/docs/production-handoff.md)

**Status:** active engineering review. Native desktop distribution, live provider grants, strict Linux worker acceptance and protected cloud deployment have independent acceptance requirements. Model calls, provider credentials and cloud execution are not implicitly enabled.

---

## Español

Minka convierte tickets en especificaciones versionadas, cambios de código trazables y evidencia de build y QA independientes. Su objetivo es que las decisiones humanas y los resultados del software entregado sean comprobables, no solo veloces. El piloto real PILOT-42 superó sus tres criterios de aceptación. El [ensayo integrado de CD](https://github.com/obahamondev/Minka/blob/cf5a111246d4a01a5504dee5b1fe58cf1d5f67d2/docs/delivery-rehearsal.md) verifica el release local y cinco escenarios ECR/ECS con transporte de prueba; la [calificación independiente de la imagen ARM64](https://github.com/obahamondev/Minka/actions/runs/53034580195/job/164218972524) pasó. El despliegue real en AWS permanece pendiente de habilitación y verificación.

[Guía de operación y recuperación](https://github.com/obahamondev/Minka/blob/5da44069ec4a4af7a91567c0923d7789ddf9b65a/docs/operations.es.md)

Built by **[Oscar Bahamonde](https://oscarbahamonde.com)**.
