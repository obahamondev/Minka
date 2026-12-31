#!/usr/bin/env bash
# Only the verified public scanner and database are downloaded. The image,
# credentials and unredacted analysis never leave the temporary runner.
set -euo pipefail
test "${GITHUB_ACTIONS:-}" = true
test "$GITHUB_REF" = refs/heads/codex/readiness-review
test "$(git rev-parse HEAD)" = "$GITHUB_SHA"
umask 077
source_dir="$PWD"
cd "$RUNNER_TEMP/qualification"
test -s operator.tar
jq -e --arg sha "$GITHUB_SHA" '.controller_sha == $sha and .release_authorized == false' rebuild.json
archive=trivy_0.77.0_Linux-64bit.tar.gz
curl --disable --proto '=https' --proto-redir '=https' --max-redirs 4 --retry 1 \
  --fail --silent --show-error --location --max-time 120 --output "$archive" \
  "https://github.com/aquasecurity/trivy/releases/download/v0.77.0/$archive"
echo "c9504e6ff8184b91e8e7266c84ad8538f76347f1e5488e07cb083855883cd9a6  $archive" | sha256sum --check
tar --extract --gzip --file "$archive" --no-same-owner trivy
test -f trivy && test ! -L trivy
mkdir home cache
scanner() {
  env -i PATH=/usr/bin:/bin HOME="$PWD/home" LANG=C ./trivy --cache-dir "$PWD/cache" \
    image --disable-telemetry --skip-version-check --no-progress "$@"
}
scanner --download-db-only
test -s cache/db/trivy.db
jq -e '.Version == 2 and (.UpdatedAt|type=="string") and (.NextUpdate | sub("\\.[0-9]+Z$";"Z") | fromdateiso8601) > now' cache/db/metadata.json
offline=(--skip-db-update --skip-java-db-update --skip-vex-repo-update --offline-scan --input operator.tar)
scanner "${offline[@]}" --scanners vuln,secret --list-all-pkgs --format json --output report.json
# Never print the findings or credential matches, even if a check fails.
jq -ec --arg sha "$GITHUB_SHA" --arg db "$(sha256sum cache/db/trivy.db | cut -d' ' -f1)" \
  --arg archive "$(sha256sum operator.tar | cut -d' ' -f1)" --slurpfile meta cache/db/metadata.json '
  select(.SchemaVersion == 2 and .ArtifactType == "container_image") |
  {schema:"minka.image.check.v1",controller_sha:$sha,trivy:"0.77.0",db_sha256:$db,
    db_updated:$meta[0].UpdatedAt,archive_sha256:$archive,
    packages:([.Results[] | select(.Type=="gobinary" and (.Target|endswith("minka"))) | .Packages[]?] | length),
    high_or_critical:([.Results[].Vulnerabilities[]? | select(.Severity=="HIGH" or .Severity=="CRITICAL")]|length),
    other_findings:([.Results[].Vulnerabilities[]? | select(.Severity!="HIGH" and .Severity!="CRITICAL")]|length),
    secrets:([.Results[].Secrets[]?]|length),release_authorized:false}
' report.json | tee scan.json
jq -e '.packages > 0 and .secrets == 0' scan.json
scanner "${offline[@]}" --format cyclonedx --output operator.cdx.json
jq -e '.bomFormat == "CycloneDX" and (.components|length>0)' operator.cdx.json
# The scratch image contains transformed JS, not its dependency manifests.
# Separate npm inputs (including build tooling) from executable image findings.
# Read the pinned commit, never directories modified by an npm lifecycle.
mkdir npm-input npm-input/quality
for input in package-lock.json quality/package-lock.json; do
  git -C "$source_dir" show "$GITHUB_SHA:frontend/$input" > "npm-input/$input"
  jq -e '.lockfileVersion == 3 and (.packages | length>1)' "npm-input/$input"
done
env -i PATH=/usr/bin:/bin HOME="$PWD/home" LANG=C ./trivy --cache-dir "$PWD/cache" \
  fs --disable-telemetry --skip-version-check --no-progress --skip-db-update \
  --skip-java-db-update --skip-vex-repo-update --offline-scan --include-dev-deps \
  --scanners vuln --list-all-pkgs --format json --output lock-report.json npm-input
jq -ec --arg sha "$GITHUB_SHA" --arg npm "$(sha256sum npm-input/package-lock.json | cut -d' ' -f1)" \
  --arg quality "$(sha256sum npm-input/quality/package-lock.json | cut -d' ' -f1)" \
  --slurpfile scan scan.json '
  select(.SchemaVersion == 2 and .ArtifactType == "filesystem") |
  {schema:"minka.npm.inventory.v1",controller_sha:$sha,trivy:$scan[0].trivy,db_sha256:$scan[0].db_sha256,
    included_dev:true,release_authorized:false,
    inventories:([.Results[] | select(.Type=="npm") |
      {lock:.Target,sha256:(if .Target=="package-lock.json" then $npm else $quality end),
       packages:([.Packages[]?]|length),
       high_or_critical:([.Vulnerabilities[]? | select(.Severity=="HIGH" or .Severity=="CRITICAL")]|length),
       other_findings:([.Vulnerabilities[]? | select(.Severity!="HIGH" and .Severity!="CRITICAL")]|length)}] | sort_by(.lock))}
  | select([.inventories[].lock] == ["package-lock.json","quality/package-lock.json"]
    and all(.inventories[]; .packages>0))
' lock-report.json | tee npm.json
sha256sum rebuild.json scan.json operator.cdx.json npm.json | tee SHA256SUMS
jq -e '.high_or_critical == 0' scan.json
