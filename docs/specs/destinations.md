# Experimental delivery integrations

These modules are separate from the pilot. None runs on startup, in the demo or as a side effect of repository publication. No hosted resources or deployment credentials are required by local tests.

## Trust boundary

Only a trusted controller may construct a release broker, destination binding and authorization callback. Each binding names a pre-provisioned revision and pins the entire destination, including its probe URL. A staging write requires an active operation permit. Production additionally requires enablement and a non-expired grant for the exact release, environment, policy, configuration, stage evidence and actor. The driver transports are privileged implementation details. Never expose them directly as tools to an agent.

Read the target again after a write. If readiness or the outcome is uncertain, park the operation and inspect it. A probe must report source, digest, readiness, health and business smoke status. A previous deployment is eligible for a single recovery only when policy permits, schema compatibility is recorded and prior verification is available. Recheck the restored target or escalate an incident. Every hosted profile must supply an explicit cost estimate, a cap, an observation interval and an evidence lifetime. A point-in-time probe requires a separate monitoring record bound to the same receipt. The broker rechecks the live staging revision, smoke and observation before promotion. Missing, late or mismatched samples cannot pass. Configure authenticated application probes before any real write.

## Durable delivery

The operator can compose [Delivery](../../internal/engine/delivery.go) with the GitHub inspection executor. Pin the delivery policy hash as the run profile version. Provide authenticated build reads, a verifier for the pinned issuer policy, a target broker, a current authorization source and a trusted known-good archive. These dependencies are intentionally absent from the public CLI. The build step imports an independently verified descriptor for the final merged source. A pending descriptor or observation releases the worker until a signal or scheduled inspection.

[Dispatch](../../internal/engine/dispatch.go) reserves the quote, records the intent and rechecks the lease and authority immediately before switching traffic. A lost write response stops the run. `Delivery.Reconcile` reads the exact revision and records a confirmed receipt. It cannot repeat the switch. A reservation remains outstanding until the provider supplies a measured cost. A failed production observation can select one compatible rollback. Only a separate `verify_rollback` observation can mark recovery complete. Failed or expired recovery requires an incident response.

`go test -race ./internal/engine -run '^TestDeliveryInspection$'` exercises that sequence with SQLite, a local object store, synthetic approvals and an in-memory target. It does not contact a registry, deploy an image or grant access.

## AWS

- GitHub Actions uses [OIDC federation](https://docs.github.com/en/actions/how-tos/secure-your-work/security-harden-deployments/oidc-in-aws). Restrict the role subject to the intended repository and protected environment and restrict audience to STS. The optional Go SDK module accepts an explicit web-identity token retriever. It does not discover personal credentials.
- Secret references select a versioned Secrets Manager ARN by binding and purpose. The local artifact store and [conditional S3 writes](https://docs.aws.amazon.com/AmazonS3/latest/API/API_PutObject.html) share a SHA-256 contract. CloudWatch metrics omit unknown token usage. Configure retention, encryption, allowed prefixes and a cost limit before use.
- [CloudWatch observation](../../integrations/aws/health.go) requires a complete series for the exact deployment. Configure an independent source of minute-level health measurements. Synthetic transport tests cannot establish that telemetry is actually being emitted.
- The ECR adapter checks repository tag immutability and matches the supplied OCI manifest to the accepted digest. A protected builder is responsible for layers, scan and SBOM. Registry tags only locate objects.
- For [ECS](https://docs.aws.amazon.com/AmazonECS/latest/APIReference/API_UpdateService.html), pre-register a task definition and review all containers and roles in CDK. The adapter checks the application container digest and stable service revision. For [Lambda](https://docs.aws.amazon.com/lambda/latest/api/API_UpdateAlias.html), publish a numbered version first. The adapter checks its ZIP checksum or image digest and uses the current alias revision for a conditional switch.
- The optional Go CDK app models retained, encrypted ECR and S3 resources with termination protection. The hosted test synthesizes the CloudFormation template offline and inspects its resource policies. Any bootstrap, account selection, cost approval, change set or deployment is a separate operator action. Retention means cleanup requires a reviewed data lifecycle.

## Other project profiles

The Vercel adapter inspects a ready, project-scoped prebuilt deployment and matching source and digest metadata. It does not rebuild a staging artifact during [promotion](https://vercel.com/docs/rest-api/projects/point-production-traffic-to-a-given-deployment) or [rollback](https://vercel.com/docs/rest-api/projects/point-production-traffic-to-a-previous-production-deployment-by-id). Validate provenance and effective environment configuration separately. Supabase projects require an independent PostgreSQL migration plan with backward compatibility, verification and a forward fix. Application rollback never implies database rollback.

## Database compatibility

For a declared migration, [the schema gate](../../internal/engine/schema.go) calls the installation's independently authenticated `VerifySchema` reader before reserving money and again at the last permit. It must return the same scoped approval, schema fingerprint, previous application digest, old and new reader results, verification time and expiry. The subject includes the approved design, candidate files, forward fix, environment, destination, exact operation and application digest. The data owner must verify the prior digest against the current environment. Rollback is bound to the failing application and the known-good replacement. Evidence has a lifetime of at most 15 minutes and must also meet the project's freshness limit. A staging decision cannot authorize production. The controller blocks destructive migrations and undeclared migration directories.

The [CI catalog check](../../ci/testdata/catalog/compatibility.sql) prepares an old reader, adds a nullable column, checks both queries against existing data, verifies row-level isolation with a read-only role and restores the earlier query against a new row. It runs in one rolled-back transaction in a disposable PostgreSQL cluster. It supplies no authorization for a Supabase project, real migration or traffic switch.

## Offline checks

```sh
go test ./internal/release
(cd integrations/aws && go test ./...)
(cd infra/cdk && go test -run TestEvidenceStack -v ./...)
```

The tests use local transports. They cannot establish cloud IAM access, hosted runtime availability, a passing real smoke test, provider billing or working production recovery.

## Release acceptance revision 03
Select exactly one low-risk Vercel Go HTTP service delivery path per [R5](production-readiness.md#r5--github-actions-and-one-continuous-deployment-demonstration). Verify the exact target, actual deploy receipt and HTTP smoke. General AWS/ECR/CDK and other destination adapters remain deferred; no paid resource provisioning. The Minka controller remains a durable application, not the sample stateless server.

## Revision 04 · Selected destination
The single interview delivery path uses Vercel frontend/Go API and separate Supabase PostgreSQL/Storage with RLS and authenticated synthetic CRUD. User chose this over AWS while AWS authentication is unavailable; no paid resources, no reuse of existing applications. AWS remains on roadmap.

## Revision 05 · local operator and offline AWS review

The [executable operator](local-operator.md) demonstrates a temporary loopback release and closure. The historical hosted catalog objective above remains pending. The current AWS integration is limited to review and tests, with no activation or account change. See the [two distinct CDK outputs](../../infra/cdk/REVIEW.md).

| Boundary | Check on the integration branch | Still needed for a real account |
| --- | --- | --- |
| ECR | `TestECRLostAcknowledgement` pins account, region, repository, build, scan and digest. Require a single OCI image manifest and typed local config and layers. Reject indexes, sidecar artifacts, remote descriptors and conflicting media types. Each publication attempt requires a fresh lookup of the immutable repository, operation tag, active state and exact digest, even after HTTP success. Uncertainty returns to the journal. | A signed builder and SBOM, a permitted upload, cost review and independent provider readback. |
| Fargate | `TestECSRevision` binds a numbered task to the service cluster and digest in the same account and region. It checks ARM64, a single unprivileged read-only container, dropped capabilities, health command, ticket log prefix, network shape, disabled public IP and ECS Exec, rollback circuit breaker and one completed primary. The active deployment must agree with the service on the subnet pair, security group, private routing configuration, launch type and platform version. Check the exact health intervals, grace period, rolling limits and absence of unexpected devices, credentials or hooks. A second inspection of the same revision sends no update. | Review effective IAM, actual subnet routes, security groups, change set, prior healthy digest, monitoring, a separate service image and a release decision. The observed fields alone cannot establish private routing or health. |
| Health | `TestHealthWindow` accepts complete, independently reported minute samples. The broker also verifies readiness, source, digest, business smoke and observation lifetime before promotion. | A real observer and fresh staging and recovery evidence. |

The integration workflow executes the nested Go module with in-memory transports and credential discovery disabled. A successful job proves the contract cases only. No operator command here obtains IAM access, publishes to ECR, runs a cloud task or authorizes spending.

## Revision 06 · TEST evidence and write boundaries

The [private TEST handoff](../../infra/cdk/REVIEW.md#private-test-handoff) binds the controller, event chain, design approval, candidate, package, independent tests and distinct CHECK and SERVICE inputs. A ZIP is issued at the latest version only. A local apply always denies, even after local release. The operator authority remains separate.

| Acceptance | Reproduction | Boundary |
| --- | --- | --- |
| Exact review and SERVICE archive | `TestRealLocalLifecycle`, Chrome and native review | Reject a swapped image or controller, truncated ZIP, wrong reviewer, changed budget or stale plan. Unknown bill, zero permitted spend. |
| Single use and scope | `TestWriteReviewScope` and `TestECRLostAcknowledgement` | The protected journal must recheck and consume a valid grant. A lost response requires readback. |
| Fargate release and stop | `TestECSRevision` | Require ECR bytes and the running digest. Reject role, network, predecessor and target drift. A missing predecessor never proves rollback. A stop receipt is narrower than account cleanup. |
| Live staging | Separate approved TEST identity, change set, spend, deployment, smoke and cleanup | Pending. No local role, test or historical receipt authorizes cloud changes. |
