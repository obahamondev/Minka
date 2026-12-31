# From ticket to release evidence

**The local service runs. AWS stays blocked.** This is an isolated rehearsal for assessing a release decision. One operator controls two synthetic roles. Production separation of people and independent provider attestations are still required.

## Run once from a clean checkout

Use Node 24, Go 1.26.12, Git, a C compiler and the locked dependencies for the root, `integrations/aws` and `frontend`. The rehearsal uses only the local module cache and loopback. Prepare dependencies in an approved build environment first. Keep all outputs outside the checkout. For a previously built controller use the same clean Git revision, including its embedded UI.

```sh
out=$(mktemp -d)
(cd frontend && npm run build)
go build -mod=readonly -buildvcs=true -trimpath -tags netgo,osusergo,sqlite_omit_load_extension -o "$out/minka" ./cmd/minka
node ci/rehearse-cd.mjs "$out/minka" "$out/evidence"
```

The last command starts the actual executable and uses its public local HTTPS interface. It pins the temporary TLS certificate, opens distinct creator and reviewer sessions, exercises the inspector component in memory and deletes the temporary workspace at exit. The output directory must be new. A partial directory without a successful `rehearsal.json` means the run did not finish. No public listener, cloud account, provider token, model or Docker daemon is needed.

## Three minutes to inspect the result

1. **What changed?** Open `rehearsal.json`. The first dispatch specification returns `pending`. The reviewer rejects it before development. The next version specifies `GET /dispatch` with `{"status":"ready"}`. Both self-approval (403) and a stale review (409) fail. The template creates a candidate, then separate Go build and QA commands check that SHA.
2. **What ran?** The reviewer authorizes only a loopback release. Minka checks HTTP 200, 405 and 404. A separate client reads the body, requests a stop and requires connection refusal. On restart, SQLite returns the identical receipt. Its `local_http` describes the native process. Packaging the ARM64 SERVICE does not prove a container ran. The CHECK image is for acceptance only.
3. **What can be promoted?** In the candidate UI, open **Delivery → AWS → SERVICE → Verify plans offline** on the latest version. Download the local receipt, plan ZIP and service archive. The receipt identifies the review, local decisions, build, tests, event head, controller, design and both image digests. Local controls grant no AWS rights. Share the review and receipt hashes via an independent channel.

For the generated example, use the printed pins. The following checks compare the exact bytes, including the final newline of the receipt.

```sh
cd "$out/evidence"
../minka aws status -review "$REVIEW" -service service.oci.tar < aws-review.zip
../minka aws verify -review "$REVIEW" -receipt "$RECEIPT" -service service.oci.tar < aws-review.zip | cmp - cd-receipt.json
```

Use `sha256:` prefixes. A different archive, receipt pin, CHECK substitution or controller fails. Keep the ZIP and OCI file private. A hash comparison proves consistency, not signer identity. The CLI emits historical observations only. A successful verification never renews an approval. `denied.json` records the intentional refusal of `aws apply`.

## What the five scenarios prove

The test-only driver reopens the exact image and binds the local approval, build and QA evidence through the receipt digest. Separate synthetic signatures, scan and SBOM inputs test the controls. There is no credential discovery. The SDK uses an in-memory transport. Each case gets a fresh temporary SQLite journal.

| Scenario | Required observation |
| --- | --- |
| ECR only | Read back the sole digest after a lost reply, restart without another write, remove the digest and retire the registry guard. No compute path. |
| First launch | Observe a cold service, one running task at the reviewed digest, independent health, drain and teardown. |
| First launch failure | Record failure, stop, verify cleanup and close as compensated. No previous release exists. |
| Healthy update | Confirm a healthy previous release, submit one update, recover the response by observation after restart and reject replay. |
| Unhealthy update | Observe the failure before verifying the previous digest, a new independent smoke result and a health window. |

Every result has `synthetic: true` and `aws_calls: 0`. The rehearsal is reproducible by behavior. Ticket times, ephemeral signatures, workspace identities and receipt hashes change between runs. These results are independent of the historical PILOT-42 inference and of the earlier ARM64 qualification. No archived scan is portable to this new image. See [protected delivery](../integrations/aws/DELIVERY.md) and [first-use gates](../integrations/aws/FIRST_USE.md) for the unresolved controls.
