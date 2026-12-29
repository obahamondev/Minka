# Reusable delivery jobs

The development caller runs the reusable Go checks on pushes to `codex/core-fixture` in a public repository. It passes the push SHA and grants only read access to repository contents. It uses a standard GitHub-hosted Ubuntu runner, does not pass secrets, and has no OpenID Connect or deployment permission. Check the exact run's head SHA and conclusion before using it as evidence. Superseded runs may be canceled.

The [first hosted run](https://github.com/obahamondev/Minka/actions/runs/52421600045) passed on [30a7dc3](https://github.com/obahamondev/Minka/commit/30a7dc384849c9db60254764e090dc190b5cbc99). The job log shows Linux amd64, Go 1.26.12, verified modules and successful tests for 14 root-module packages. Recheck the public evidence from the CLI without a GitHub credential.

```sh
minka ci -repo obahamondev/Minka -run 52421600045 -sha 30a7dc384849c9db60254764e090dc190b5cbc99
```

The command verifies the repository, push event, branch, workflow file, head SHA, attempt number, job, successful steps and final run status. A skipped job, a new attempt during verification or an unrelated commit cannot supply this receipt. Public requests use no credential and ask HTTP caches to revalidate. The receipt is diagnostic evidence for that commit only. It does not authorize a merge or a release.

The release workflow remains callable only. No development job invokes it.

The CI job compares the checkout to the invoking SHA, verifies pinned module content and runs Go checks with a read-only token. Use the exact merge SHA for the final job. A different candidate or pull request head invalidates earlier review and check evidence.

The experimental release job requires a protected main branch and either a protected push or manual dispatch from a reviewed caller. Configure a release environment with required reviewers, branch restrictions, approved account, registry, region and a short-lived publishing role. Its OIDC policy must restrict the caller repository and environment. Never inherit unrelated secrets. Review the caller's Dockerfile, lockfiles, ignore rules and any referenced actions before enabling it. This controller repository intentionally supplies no production application image or caller.

Package and scan run before the credentialed job. The publisher checks archive and image configuration identity, requires an immutable ECR repository, inspects before upload and rechecks after success or uncertain completion. A registry collision with different contents stops the workflow. The release evidence includes the image digest, provenance attestation and SBOM. Do not treat a workflow event alone as a promotion grant. Resolve the run, verify the attestation, final checks and protected branch policy, then bind staging and production decisions separately.

Required release environment variables are MINKA_AWS_ACCOUNT, MINKA_REGION, MINKA_ECR_REPOSITORY and MINKA_PUBLISH_ROLE. The configuration template is untested on hosted runners. The release path can incur charges and is outside the local pilot.
