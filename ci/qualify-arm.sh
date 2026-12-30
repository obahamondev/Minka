#!/usr/bin/env bash
# Hosted sandbox for the controller's bounded, synthetic /pulse acceptance
# image only. No image from a pull request, user input, agent or registry.
set -euo pipefail
umask 077
test "${GITHUB_ACTIONS:-}" = true
test "$GITHUB_REPOSITORY" = obahamondev/Minka
test "$GITHUB_REF" = refs/heads/codex/readiness-review
test "$(git rev-parse HEAD)" = "$GITHUB_SHA"
test "$(uname -m)" = aarch64
test "$(go env GOVERSION)" = go1.26.12
test -z "$(git status --porcelain)"
go mod download
go mod verify
GOPROXY=off MINKA_VERIFY_ARM=1 go test -mod=readonly -count=1 -timeout=5m -run '^TestRealLocalLifecycle$' -v ./internal/localrun
git diff --exit-code -- go.mod go.sum
cd "$RUNNER_TEMP/arm-validation"
jq -e --arg sha "$GITHUB_SHA" '
 .schema=="minka.arm64.check.v1" and .controller_sha==$sha and .synthetic==true and
 .release_authorized==false and .rebuilds==2 and .accepted==3 and
 .validation.compile.SHA==.candidate and .validation.compile.Exit==0 and .validation.tests==.tests and
 .validation.purpose=="acceptance-only" and .validation.platform=="linux/arm64"
' proof.json
digest() { sha256sum "$1" | cut -d' ' -f1; }
test "sha256:$(digest validation.tar)" = "$(jq -er .validation.archive proof.json)"
candidate="$(jq -er .candidate proof.json)"
config="$(jq -er .validation.config proof.json)"
manifest="$(jq -er .validation.manifest proof.json)"
[[ $candidate =~ ^[0-9a-f]{40}$ && $config =~ ^sha256:[0-9a-f]{64}$ && $manifest =~ ^sha256:[0-9a-f]{64}$ ]]
tar -xOf validation.tar index.json | jq -e --arg manifest "$manifest" '.manifests|length==1 and .[0].digest==$manifest'
tar -xOf validation.tar "blobs/sha256/${manifest#sha256:}" > manifest.json
test "sha256:$(digest manifest.json)" = "$manifest"
jq -e --arg config "$config" '.config.digest==$config and (.layers|length==1)' manifest.json

# Only fixed scanner and public database downloads are permitted here. The
# analysis below runs against the local archive without a registry lookup.
archive=trivy_0.77.0_Linux-ARM64.tar.gz
curl --disable --proto '=https' --proto-redir '=https' --max-redirs 4 --retry 1 \
  --fail --silent --show-error --location --max-time 120 --output "$archive" \
  "https://github.com/aquasecurity/trivy/releases/download/v0.77.0/$archive"
echo "fd74c0251b136a68532f1cdbe38c3a52c2da1b4f11b0b81f643babfbc36ca595  $archive" | sha256sum --check
tar --extract --gzip --file "$archive" --no-same-owner trivy
test -f trivy && test ! -L trivy
mkdir home cache
scanner() {
  env -i PATH=/usr/bin:/bin HOME="$PWD/home" LANG=C ./trivy --cache-dir "$PWD/cache" \
    image --disable-telemetry --skip-version-check --no-progress "$@"
}
scanner --download-db-only
test -s cache/db/trivy.db
jq -e '.Version==2 and (.NextUpdate | sub("\\.[0-9]+Z$";"Z") | fromdateiso8601)>now' cache/db/metadata.json
offline=(--skip-db-update --skip-java-db-update --skip-vex-repo-update --offline-scan --input validation.tar)
scanner "${offline[@]}" --scanners vuln,secret --list-all-pkgs --format json --output private-report.json
jq -ec --arg db "$(digest cache/db/trivy.db)" --slurpfile meta cache/db/metadata.json '
  select(.SchemaVersion==2 and .ArtifactType=="container_image") |
  {trivy:"0.77.0",db_sha256:$db,db_updated:$meta[0].UpdatedAt,
   packages:([.Results[] | select(.Type=="gobinary" and (.Target|endswith("verify"))) | .Packages[]?]|length),
   high_or_critical:([.Results[].Vulnerabilities[]? | select(.Severity=="HIGH" or .Severity=="CRITICAL")]|length),
   other_findings:([.Results[].Vulnerabilities[]? | select(.Severity!="HIGH" and .Severity!="CRITICAL")]|length),
   secrets:([.Results[].Secrets[]?]|length)}
' private-report.json | tee scan.json
jq -e '.packages>0 and .high_or_critical==0 and .secrets==0' scan.json
scanner "${offline[@]}" --format cyclonedx --output validation.cdx.json
jq -e '.bomFormat=="CycloneDX" and (.components|length>0)' validation.cdx.json

docker load --input validation.tar
tag="minka-verify:$candidate"
docker image inspect "$tag" | jq -e --arg id "$config" --arg head "$candidate" --arg tests "$(jq -er .tests proof.json)" '
 length==1 and (.[0] | .Id==$id and .Architecture=="arm64" and .Os=="linux" and
 .Config.User=="65532:65532" and .Config.Entrypoint==["/verify"] and
 .Config.Cmd==["-test.v","-test.count=1","-test.timeout=30s"] and
 .Config.Labels["io.minka.tests"]==$tests and .Config.Labels["org.opencontainers.image.revision"]==$head)'
# Run by the verified config ID, never by a mutable tag.
docker run --rm --pull=never --network=none --ipc=none --read-only --cap-drop=ALL \
  --security-opt=no-new-privileges=true --pids-limit=48 --cpus=1 --memory=128m --memory-swap=128m \
  "$config" | tee checks.log
test "$(grep -c '^--- PASS: ' checks.log)" = 3
test "$(awk '/^--- PASS: / {print $3}' checks.log | sort -u | wc -l)" = 3
test "$(tail -1 checks.log)" = PASS
jq -c --argjson run "$GITHUB_RUN_ID" --argjson attempt "$GITHUB_RUN_ATTEMPT" \
  --arg checks "$(digest checks.log)" --arg sbom "$(digest validation.cdx.json)" --slurpfile scan scan.json '
  {schema:"minka.validation.ci.v1",controller:.controller_sha,run:$run,attempt:$attempt,
  candidate,tests,manifest:.validation.manifest,archive:.validation.archive,config:.validation.config,
  rebuilds,checks:3,results_sha256:$checks,sbom_sha256:$sbom,scan:$scan[0],synthetic:true,release_authorized:false}' proof.json | tee validation.json
sha256sum proof.json manifest.json validation.json scan.json checks.log validation.cdx.json > SHA256SUMS
