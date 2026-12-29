# Project decisions

1. The controller owns durable state. Tracker revisions, scoped grants and agent output are inputs to checks. Individual phases exchange verified artifacts.
2. The first supported development example uses a small local ticket, deterministic Go generation, an actual Go test process and a local build. It does not require a cloud account or model session.
3. The preferred delivery path for phases 06 and 07 is **GitHub Actions → Amazon ECR → AWS targets managed with AWS CDK**. Registry and deployment interfaces remain independent. Use immutable image digests and short-lived, environment-scoped roles. A reviewed CDK change is a separate infrastructure decision. No deployment or paid resources are implied by selecting this path.
4. Design influences include [Symphony](https://github.com/openai/symphony/tree/be10a1b79df723d6d7612b5651c8522704dafb2e) for tracker reconciliation and [Archon](https://github.com/coleam00/Archon/tree/25f03a1325bf1bb56b96fe37053edd31eba98a61) for workflow dependencies and context boundaries. No code from those repositories is included. This project additionally binds release evidence and approvals to exact inputs.
5. The Go module pins the SQLite driver (MIT), PostgreSQL driver (MIT) and YAML parser (MIT/Apache-2.0). Verify downloaded modules with Go's checksum database and `go mod verify`.

6. Prefer Codex behind a runtime port, GitHub Issues behind a tracker port, and GitHub pull requests for reviewed changes. Jira, Linear, Notion and Slack retain distinct scope and event semantics.
7. Use Docker/ECR for AWS container workloads. Vercel and Supabase remain complementary choices where the approved plan calls for frontend hosting or managed relational data. No Kubernetes, Kafka or separate orchestration platform is required.
8. For a hosted project, use GitHub OIDC to obtain an AWS role, scoped secret references in Secrets Manager, S3 for artifacts/specifications/logs and OpenTelemetry to CloudWatch for trace, failure and metering records. Keep model usage and actual provider billing separate. Local storage uses SQLite until distributed access warrants PostgreSQL.

9. The near-term product acceptance target is [SPEC-18 rev03](production-readiness.md): real Astra ticket, embedded live console, three identity/tracker integrations, governance, independent CI and one verifiable Vercel generated-workload deployment. Full destination matrix and production promotion remain future work; no representation of production readiness without evidence.
