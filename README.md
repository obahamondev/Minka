<picture>
  <img src="docs/minka-cover.svg" width="1200" alt="Minka — AI-native software factory. From ticket to verified evidence.">
</picture>

# Minka

**Codex-first, durable agentic software delivery orchestration in Go.**

Minka is a software delivery harness that connects a work item to its reviewed design, the code revision that implements it, and the checks that ran on that revision. It is designed for teams that want agents to do more than generate code: scope the work, pause for decisions, preserve context across retries, and make each outcome auditable.

[Engineering implementation](https://github.com/obahamondev/Minka/tree/129ffa13dc6d2d6b92c60a63afeadb198b599894) · [Console walkthrough](https://github.com/obahamondev/Minka/blob/129ffa13dc6d2d6b92c60a63afeadb198b599894/docs/evidence/README.md) · [Portable pilot contract](https://github.com/obahamondev/Minka/blob/c4dd92c7bfdd31abec0a7471870e3b9051c2dd8a/docs/specs/portable-pilot.md) · [Español](#español)

## How it works

```mermaid
flowchart LR
    A[Ticket / intake] --> B[Specification]
    B --> C{Human review}
    C -->|Approved revision| D[Development]
    D --> E[Candidate commit]
    E --> F[Independent build]
    E --> G[Independent QA]
    F --> H{Evidence gate}
    G --> H
    H -->|Explicitly authorized| I[Package and deploy]
    H -->|Blocked| J[Investigate / new revision]
    J --> B
```

- **A durable control plane.** Workflows, attempts, scoped tickets, project policies, reviews and events survive restarts.
- **Human governance.** Approval binds to an exact revision and manifest, not to a mutable ticket title. Changes have their own impact review and policy gates.
- **Independent evidence.** Build and QA are tied to the same candidate commit; a model's own success claim does not count as verification.
- **A private live console.** Go and Nuxt provide a bilingual seven-stage lifecycle, Kanban, ticket inspector, event stream, protected Knowledge and approval inbox.
- **Cost and state transparency.** Observed usage is distinguished from estimates; missing measurements remain unknown.
- **Designed for extension.** Typed tracker, agent-runtime and deployment boundaries keep the initial Codex/GitHub path separate from additional providers.

## Verified pilot: real agent execution

On December 29, 2026, **PILOT-42** traversed specification, explicit human approval, development, and independent build and QA for one bounded, stateless Go endpoint.

| Stage | Observed evidence |
| --- | --- |
| Specification | Real Codex model turn; 612 observed tokens |
| Human review | Exact design manifest approved by the operator |
| Development | Separate real model turn; 761 observed tokens |
| Candidate | [`719783c`](https://github.com/obahamondev/Minka/commit/719783c0b4fab3e9a6ee652e5aeddeba8118e1f4) |
| Build and QA | [Independent isolated jobs passed](https://github.com/obahamondev/Minka/actions/runs/52530045557/attempts/1) |
| Acceptance | GET `/ready` → JSON 200; POST → 405; unknown route → 404 |
| Usage | **1,373 observed tokens** across the two approved turns |

This was a real model pilot in the experimental macOS worker path, not a template fixture. The CI jobs checked the exact generated candidate independently. **No deployment, production environment or monetary cost was verified by this pilot.** The portable observation is distinct from the strict Linux worker's attestation.

## Console and engineering evidence

<a href="https://github.com/obahamondev/Minka/blob/129ffa13dc6d2d6b92c60a63afeadb198b599894/docs/evidence/README.md">
  <img src="https://raw.githubusercontent.com/obahamondev/Minka/129ffa13dc6d2d6b92c60a63afeadb198b599894/docs/evidence/minka-overview.png" width="1000" alt="Captured Minka console session showing the lifecycle view and a synthetic local ticket">
</a>

Published integration revision [`129ffa1`](https://github.com/obahamondev/Minka/commit/129ffa13dc6d2d6b92c60a63afeadb198b599894):

- [Chrome browser suite: 34 checks passed](https://github.com/obahamondev/Minka/actions/runs/52516460840) — authenticated local console, ticket lifecycle, review and authorization boundaries.
- [Go + PostgreSQL integration passed](https://github.com/obahamondev/Minka/actions/runs/52516460906) — core control-plane and isolated test database policy checks.
- [macOS ARM64 native console checks passed](https://github.com/obahamondev/Minka/actions/runs/52516460885).

The screenshot is from a real browser session with **synthetic** tickets. Console verification and the real model pilot are separate evidence; neither establishes a multi-tenant production deployment.

## Technology and architecture

| Layer | Technology / approach |
| --- | --- |
| Controller | Go, typed workflow and policy interfaces |
| State | SQLite for local operation; PostgreSQL tested in isolated integration |
| UI | Nuxt, TypeScript, bilingual responsive console, WebGL lifecycle view with 2D fallback |
| Agents | Codex-first, isolated sessions and explicit permissions |
| CI | GitHub Actions, independent candidate build and acceptance checks |
| Deployment | Separate reviewed target adapters; Docker, AWS CDK/ECR, Vercel and Supabase are planned or experimental paths |
| Observability | Durable event history, SSE, evidence and recorded usage provenance |

## Try the integration revision

The default branch is this public project overview. **The implementation is on `codex/product-integration`**, with a separately pinned portable pilot branch. Start at the exact verified integration revision rather than assuming all experimental code has been merged into `main`.

```bash
git clone https://github.com/obahamondev/Minka.git
cd Minka
git checkout 129ffa13dc6d2d6b92c60a63afeadb198b599894
```

[Read the exact setup instructions](https://github.com/obahamondev/Minka/blob/129ffa13dc6d2d6b92c60a63afeadb198b599894/README.md) for Go/Node prerequisites, a clean local console smoke check and private account setup. No provider registration, model execution or external deployment is enabled implicitly.

Explore the [implementation acceptance register](https://github.com/obahamondev/Minka/blob/129ffa13dc6d2d6b92c60a63afeadb198b599894/docs/acceptance.md), [architecture decisions](https://github.com/obahamondev/Minka/blob/129ffa13dc6d2d6b92c60a63afeadb198b599894/docs/specs/decisions.md) and [technical review documents](https://github.com/obahamondev/Minka/blob/129ffa13dc6d2d6b92c60a63afeadb198b599894/docs/specs/design-artifacts.md).

## Current status

**Active development — not production-ready.** The private console is verified, and the bounded model pilot has passed independent CI. Live provider OAuth, production tracker grants, strict Linux worker admission and an authenticated multi-component release remain separate verification gates. No cloud deployment is represented as complete.

## Español

**Minka es una software factory agentic, Codex-first, desarrollada en Go.** Transforma tickets en especificaciones revisables, cambios de código con identidad verificable y evidencia de build y QA independientes. La consola Go/Nuxt permite inspeccionar el ciclo de vida, revisar cambios y consultar trazabilidad sin confundir una aprobación con permiso para ejecutar o desplegar.

El piloto real PILOT-42 completó dos turnos independientes (1,373 tokens observados), aprobación humana y CI sobre el mismo commit. El producto está en desarrollo activo; todavía no es un servicio de producción desplegado.

[Guía en español](https://github.com/obahamondev/Minka/blob/129ffa13dc6d2d6b92c60a63afeadb198b599894/docs/demo.es.md) · [Operación y recuperación](https://github.com/obahamondev/Minka/blob/129ffa13dc6d2d6b92c60a63afeadb198b599894/docs/operations.es.md)

---

Built by **[Oscar Bahamonde](https://oscarbahamonde.com)**.
