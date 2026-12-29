#!/usr/bin/env bash
# The official executable is a test input only. It never runs on the host,
# sees a checkout, receives an identity or connects to a provider.
set -euo pipefail
test "${GITHUB_ACTIONS:-}" = true
test "$(git rev-parse HEAD)" = "$GITHUB_SHA"
test "$(uname -m)" = x86_64
base="$(mktemp -d "${RUNNER_TEMP:?}/minka-handshake.XXXXXXXX")"
trap 'if [[ "$base" == "$RUNNER_TEMP"/minka-handshake.* ]]; then rm -rf -- "$base"; fi' EXIT
mkdir "$base/context"
version=0.180.0
asset=codex-app-server-x86_64-unknown-linux-musl.zst
digest=0243e38522b1f7397e14953dfe8406e4e3024d4fbd56a83480386e544a6af51d
curl -q --proto '=https' --proto-redir '=https' --retry 2 --retry-max-time 100 \
  --max-time 90 --max-filesize 75000000 -fsSL \
  "https://github.com/openai/codex/releases/download/rust-v$version/$asset" -o "$base/server.zst"
printf '%s  %s\n' "$digest" "$base/server.zst" | sha256sum --check --status
zstd -qdc "$base/server.zst" > "$base/context/codex-app-server"
chmod 0555 "$base/context/codex-app-server"
CGO_ENABLED=0 go build -trimpath -buildvcs=false -mod=readonly -o "$base/context/probe" ./ci/testdata/appserver
cp ci/testdata/appserver/Dockerfile "$base/context/"
image="$(docker build --network=none --pull=false -q "$base/context")"
[[ "$image" =~ ^sha256:[0-9a-f]{64}$ ]]
docker run --rm --pull=never --read-only --network none --ipc none \
  --cap-drop ALL --security-opt no-new-privileges=true --user 65532:65532 \
  --cpus=2 --pids-limit=96 --memory=768m --memory-swap=768m \
  --tmpfs /tmp:rw,nosuid,nodev,noexec,mode=1777,size=134217728 \
  --ulimit nofile=256:256 --ulimit fsize=16777216:16777216 "$image"
printf 'Codex App Server %s verified offline at %s (archive sha256:%s)\n' "$version" "$GITHUB_SHA" "$digest"
