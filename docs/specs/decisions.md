# Project decisions

1. The controller owns durable state. Tracker revisions, scoped grants and agent output are inputs to checks. Individual phases exchange verified artifacts.
2. The first supported development example uses a small local ticket, deterministic Go generation, an actual Go test process and a local build. It does not require a cloud account or model session.
3. The preferred delivery path for phases 06 and 07 is **GitHub Actions → Amazon ECR → AWS targets managed with AWS CDK**. Registry and deployment interfaces remain independent. Use immutable image digests and short-lived, environment-scoped roles. A reviewed CDK change is a separate infrastructure decision. No deployment or paid resources are implied by selecting this path.
4. Design influences include [Symphony](https://github.com/openai/symphony/tree/be10a1b79df723d6d7612b5651c8522704dafb2e) for tracker reconciliation and [Archon](https://github.com/coleam00/Archon/tree/25f03a1325bf1bb56b96fe37053edd31eba98a61) for workflow dependencies and context boundaries. No code from those repositories is included. This project additionally binds release evidence and approvals to exact inputs.
5. The Go module pins the SQLite driver (MIT), PostgreSQL driver (MIT) and YAML parser (MIT/Apache-2.0). Verify downloaded modules with Go's checksum database and `go mod verify`.
