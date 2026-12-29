#!/usr/bin/env bash
# Offline, check-only job. Only this repository's isolation probe and the
# verified Go distribution enter the build context. No host mounts.
set -euo pipefail
test "${GITHUB_ACTIONS:-}" = true
test "$(git rev-parse HEAD)" = "$GITHUB_SHA"
test "$(go env GOVERSION)" = go1.26.12
test "$(go env GOOS)" = linux
base="$(mktemp -d "${RUNNER_TEMP:?}/minka-namespace.XXXXXXXX")"
trap 'if [[ "$base" == "$RUNNER_TEMP"/minka-namespace.* ]]; then rm -rf -- "$base"; fi' EXIT
mkdir "$base/src"
cp ci/testdata/containment/{go.mod,main.go,containment_test.go} "$base/src/"
cp ci/testdata/containment/Dockerfile "$base/"
goroot="$(go env GOROOT)"
mkdir "$base/go"
for name in bin pkg src lib VERSION go.env; do
  cp -R "$goroot/$name" "$base/go/"
done
image="$(docker build --network=none --pull=false -q "$base")"
[[ "$image" =~ ^sha256:[0-9a-f]{64}$ ]]
offline_go() {
  docker run --rm --pull=never --read-only --network none --ipc none \
    --cap-drop ALL --security-opt no-new-privileges=true --user 65532:65532 \
    --cpus=2 --pids-limit=96 --memory=1024m --memory-swap=1024m \
    --tmpfs /tmp:rw,nosuid,nodev,exec,mode=1777,size=536870912 \
    --ulimit nofile=256:256 --ulimit fsize=67108864:67108864 "$image" "$@"
}
test "$(offline_go env GOVERSION)" = go1.26.12
offline_go build -trimpath -buildvcs=false -mod=readonly -o /tmp/service main.go
offline_go test -json -buildvcs=false -mod=readonly -count=1 -timeout=15s main.go containment_test.go > "$base/events.json"
jq -se '
  all(.[]; .Action!="fail" and .Action!="skip") and
  .[-1].Action=="pass" and .[-1].Test==null and
  ([.[]|select(.Action=="pass" and .Test!=null)|.Test]|sort)
    == ["TestLimits","TestNoExternalInterface","TestNoHostAuthority","TestRestrictedProcess"]
' "$base/events.json"
printf 'Offline Go sandbox passed 4 containment checks at %s (image %s)\n' "$GITHUB_SHA" "$image"
sha256sum "$base/events.json" | cut -d' ' -f1
