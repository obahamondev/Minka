# Reusable delivery jobs

## Production closure checks on the review branch

The additional `qualification` suite binds its workflow and check scripts to the submitted SHA. Run `minka ci -suite qualification -branch codex/readiness-review -repo obahamondev/Minka -sha "$SHA" -run "$RUN"` from the matching clean build. Require successful, ordered steps on one push attempt. This receipt alone cannot approve release, worker access, topology changes or a migration.

* Race detection covers the root Go module. Go 1.26.12 and Node 24 build the static operator with the embedded frontend. Compare two Nuxt file lists, separate Go build caches, binary bytes and the Docker configuration including its root filesystem digest. Fixed source times apply only to generated files. Transport tar headers and per-invocation provenance are outside the reproducibility assertion. The check runs the entry point in a read-only container without a network, registry login, capabilities or host mounts.
* The image gate uses the [immutable Trivy 0.77.0 release](https://github.com/aquasecurity/trivy/releases/tag/v0.77.0) with a pinned archive digest. Check database freshness before offline analysis. Require a recognized Go binary, no HIGH or CRITICAL vulnerabilities and no secret findings. Retain the CycloneDX image inventory, counts and SHA-256s for seven days. Trivy cannot enumerate all JavaScript from a transformed bundle. A separate offline [npm inventory](https://trivy.dev/docs/latest/coverage/language/nodejs/) checks both exact frontend lockfiles, including development dependencies, against the same database. Preserve the per-lock counts alongside the image report. Inspect any advisory before proposing a release. Lockfile findings alone do not establish reachability in the shipped UI.
* Compare the offline CloudFormation output of the reviewed `7bd95fb` source and the candidate. Compile each pinned CDK module with the same harness. Run JSII in an unprivileged, network-disabled container. A mismatch blocks the check until reviewed. This comparison does not access AWS, inspect drift in a deployed stack or estimate a bill.


The development caller runs the reusable Go checks on pushes to `codex/core-fixture` in a public repository. It passes the push SHA and grants only read access to repository contents. It uses a standard GitHub-hosted Ubuntu runner, does not pass secrets, and has no OpenID Connect or deployment permission. Check the exact run's head SHA and conclusion before using it as evidence. Superseded runs may be canceled.

The [first hosted run](https://github.com/obahamondev/Minka/actions/runs/52421600045) passed on [30a7dc3](https://github.com/obahamondev/Minka/commit/30a7dc384849c9db60254764e090dc190b5cbc99). The job log shows Linux amd64, Go 1.26.12, verified modules and successful tests for 14 root-module packages. Recheck the public evidence from the CLI without a GitHub credential.

```sh
minka ci -repo obahamondev/Minka -run 52421600045 -sha 30a7dc384849c9db60254764e090dc190b5cbc99
```

The command verifies the repository, push event, branch, workflow file, head SHA, attempt number, job, successful steps and final run status. A skipped job, a new attempt during verification or an unrelated commit cannot supply this receipt. Public requests use no credential and ask HTTP caches to revalidate. The receipt is diagnostic evidence for that commit only. It does not authorize a merge or a release.

The [expanded check for 95a3c56](https://github.com/obahamondev/Minka/actions/runs/52429312090) verified the Go controller, disposable TLS PostgreSQL and migration, offline AWS adapters, CDK template synthesis and a static operator image. It also compiled and tested a [dedicated containment probe](../../ci/testdata/containment) in non-root, read-only, network-disabled containers without host mounts. The job took 184 seconds. This duration measures elapsed job time. It supplies no billing information.

```sh
minka ci -full -repo obahamondev/Minka -run 52429312090 -sha 95a3c5670ccdd283283b90f556d233a1a4f1a10a
```

The full verifier requires all seven named steps and reports start, end and duration. The basic verifier also accepts historical development runs before the extra checks were added. The v2 receipt includes the validated steps. Use the verifier version associated with a receipt when comparing saved proof hashes.

The [offline protocol check](../../ci/check-appserver.sh) uses the Linux x86-64 musl App Server archive from [OpenAI Codex 0.180.0](https://github.com/openai/codex/releases/tag/rust-v0.180.0). The job pins its SHA-256 before decompression. Only the unprivileged, network-disabled test container can execute the binary. Its private home directories are empty. The Minka client must complete initialization and see that authentication is required with no account. The probe blocks every outgoing method except `initialize`, `initialized` and `account/read` with refresh disabled. The image is never pushed.

Use `minka ci -protocol` with the repository, run and exact SHA to require this eighth check as well as the seven full checks. Successful denial in a signed-out container tests interoperability and the absence of a credential. It does not establish model access or usage authorization.

The release workflow remains callable only. No development job invokes it.

The CI job compares the checkout to the invoking SHA, verifies pinned module content and runs Go checks with a read-only token. Use the exact merge SHA for the final job. A different candidate or pull request head invalidates earlier review and check evidence.

The experimental release job requires a protected main branch and either a protected push or manual dispatch from a reviewed caller. Configure a release environment with required reviewers, branch restrictions, approved account, registry, region and a short-lived publishing role. Its OIDC policy must restrict the caller repository and environment. Never inherit unrelated secrets. Review the caller's Dockerfile, lockfiles, ignore rules and any referenced actions before enabling it. The root scratch Dockerfile accepts only the static operator from `bash ci/prepare-operator.sh`. A future reviewed release caller for that operator must explicitly select `operator_image: true`. No release caller is included.

Package and scan run before the credentialed job. The publisher checks archive and image configuration identity, requires an immutable ECR repository, inspects before upload and rechecks after success or uncertain completion. A registry collision with different contents stops the workflow. The release evidence includes the image digest, provenance attestation and SBOM. Do not treat a workflow event alone as a promotion grant. Resolve the run, verify the attestation, final checks and protected branch policy, then bind staging and production decisions separately.

Required release environment variables are MINKA_AWS_ACCOUNT, MINKA_REGION, MINKA_ECR_REPOSITORY and MINKA_PUBLISH_ROLE. The configuration template is untested on hosted runners. The release path can incur charges and is outside the local pilot.

## Console packaging

The release target is one Go control-plane binary. After the two-session pilot, build Nuxt, Vue, TypeScript and shadcn-vue into static assets, embed the reviewed output with Go embed and serve the SPA, REST API and SSE on one origin. Run a binary smoke check from an empty working directory. Local startup remains loopback-only. Hosted access requires an explicitly configured HTTPS identity boundary. Never bundle credentials, model sessions or the independent worker image. A successful binary check cannot authorize deployment.

## Release acceptance revision 03
[R5](production-readiness.md#r5--github-actions-and-one-continuous-deployment-demonstration) requires independent real GitHub Actions build+QA on the same candidate SHA and one approved, separately scoped Vercel deployment of the reviewed generated workload with smoke evidence. This is not an automatic main-branch deployment. Preserve all existing custody and policy gates; broader CD remains deferred.

## Revision 04 · Multi-component sample delivery
R5 now delivers the approved catalog frontend and actual Go API plus PostgreSQL and private storage on a dedicated Supabase project, not a stateless-only sample. Pilot-42 first verifies the runtime. Candidate, migrations, immutable integration QA and scoped preview deployment are separate evidence. No credentials in candidate jobs.
