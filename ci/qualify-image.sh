#!/usr/bin/env bash
# Compare the source-built console, static binary and runnable image. Docker
# transport tar headers and invocation-specific attestations are separate.
set -euo pipefail
test "${GITHUB_ACTIONS:-}" = true
test "$GITHUB_REF" = refs/heads/codex/readiness-review
test "$(git rev-parse HEAD)" = "$GITHUB_SHA"
test -z "$(git status --porcelain)"
export GOTOOLCHAIN=local GOWORK=off NUXT_TELEMETRY_DISABLED=1 NITRO_TELEMETRY_DISABLED=1
export SOURCE_DATE_EPOCH="$(git show -s --format=%ct HEAD)" TZ=UTC
out=$(mktemp -d "$RUNNER_TEMP/rebuild.XXXXXXXX")
go mod download
go mod verify
npm --prefix frontend ci --ignore-scripts --no-audit --no-fund
go version
node --version
docker --version
docker buildx version
export GOPROXY=off npm_config_offline=true
for attempt in 1 2; do
  tag="minka-check:$GITHUB_SHA-$attempt"
  npm --prefix frontend run build
  test -z "$(git status --porcelain)"
  jq -e --arg id "$GITHUB_SHA" --argjson epoch "$SOURCE_DATE_EPOCH" \
    '.id == $id and .timestamp == $epoch * 1000' frontend/bundle/_minka/builds/latest.json
  (cd frontend/bundle; find . -type f -print0 | LC_ALL=C sort -z | xargs -0 sha256sum) > "$out/$attempt.assets"
  export GOCACHE="$out/go-cache-$attempt"
  bash ci/prepare-operator.sh
  bin/minka version | jq -e --arg head "$GITHUB_SHA" '.modified == false and .commit == $head'
  if [[ $attempt == 1 ]]; then
    cp bin/minka "$out/first"
    go run -mod=readonly ci/check-console.go -operator bin/minka -require-ui
  else
    diff -u "$out/1.assets" "$out/2.assets"
    cmp "$out/first" bin/minka
  fi
  touch -d "@$SOURCE_DATE_EPOCH" bin/minka
  docker build --network=none --pull=false --no-cache --build-arg "SOURCE_DATE_EPOCH=$SOURCE_DATE_EPOCH" --tag "$tag" .
  # Read the runnable OCI config and actual, uncompressed layer commitments.
  # This comparison is independent of the host Docker image store format.
  docker save --output "$out/$attempt.tar" "$tag"
  config=$(tar -xOf "$out/$attempt.tar" manifest.json | jq -er 'select(length == 1) | .[0].Config')
  [[ $config =~ ^(blobs/sha256/[0-9a-f]{64}|[0-9a-f]{64}\.json)$ ]]
  tar -xOf "$out/$attempt.tar" "$config" > "$out/$attempt.config"
  jq -e '.config.User == "65532:65532" and .config.Entrypoint == ["/minka"] and
    .config.Cmd == ["help"] and .os == "linux" and .architecture == "amd64" and
    (.rootfs.diff_ids | length == 1)' "$out/$attempt.config"
done
cmp "$out/1.config" "$out/2.config"
run_operator() {
  docker run --rm --pull=never --read-only --network=none --ipc=none --cap-drop ALL \
    --security-opt no-new-privileges=true --pids-limit=64 --memory=128m --memory-swap=128m --cpus=1 \
    "$tag" "$@"
}
run_operator version | jq -e --arg head "$GITHUB_SHA" '.commit == $head and .modified == false and .os == "linux"'
test "$(run_operator validate)" = "$(bin/minka validate)"
run_operator access-check | jq -e '.provider_requests == 0 and .live_verified == false'
mkdir -m 700 "$RUNNER_TEMP/qualification"
cp "$out/2.tar" "$RUNNER_TEMP/qualification/operator.tar"
digest() { sha256sum "$1" | cut -d' ' -f1; }
jq -cn --arg sha "$GITHUB_SHA" --arg ui "$(digest "$out/1.assets")" --arg executable "$(digest bin/minka)" \
  --arg config "$(digest "$out/1.config")" --arg layer "$(jq -r '.rootfs.diff_ids[0]' "$out/1.config")" \
  '{schema:"minka.rebuild.v1",controller_sha:$sha,builds:2,ui_manifest_sha256:$ui,executable_sha256:$executable,config_sha256:$config,layer:$layer,release_authorized:false}' \
  | tee "$RUNNER_TEMP/qualification/rebuild.json"
