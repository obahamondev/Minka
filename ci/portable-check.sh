#!/usr/bin/env bash
# Run only on an isolated, disposable GitHub-hosted runner. No shell text,
# Dockerfile, test or job parameter is read from the generated source.
set -euo pipefail
test "${GITHUB_ACTIONS:-}" = true
test "$RUNNER_ENVIRONMENT" = github-hosted
test "$(git rev-parse HEAD)" = "$GITHUB_SHA"
test "$(go env GOVERSION)" = go1.26.12
case "$1" in build|qa) ;; *) exit 2 ;; esac
base="$(mktemp -d "$RUNNER_TEMP/pilot42.XXXXXXXX")"
mkdir "$base/go" "$base/src"
cp ci/testdata/containment/Dockerfile "$base/"
cp pilots/PILOT-42/{go.mod,main.go} "$base/src/"
if [[ "$1" == qa ]]; then cp pilots/PILOT-42/main_test.go "$base/src/"; fi
goroot="$(go env GOROOT)"
for name in bin pkg src lib VERSION go.env; do cp -R "$goroot/$name" "$base/go/"; done
image="$(docker build --network=none --pull=false -q "$base")"
[[ "$image" =~ ^sha256:[0-9a-f]{64}$ ]]
isolated_go() {
  docker run --rm --pull=never --read-only --network none --ipc none \
    --cap-drop ALL --security-opt no-new-privileges=true --user 65532:65532 \
    --cpus=2 --pids-limit=96 --memory=1024m --memory-swap=1024m \
    --tmpfs /tmp:rw,nosuid,nodev,exec,mode=1777,size=536870912 \
    --ulimit nofile=256:256 --ulimit fsize=67108864:67108864 "$image" "$@"
}
# Keep model-controlled diagnostics out of the Actions command stream.
if [[ "$1" == build ]]; then
  isolated_go build -buildvcs=false -trimpath -mod=readonly -o /tmp/readiness main.go >"$base/build.log" 2>&1
  echo 'Offline build succeeded'
else
  isolated_go test -json -buildvcs=false -mod=readonly -count=1 -timeout=15s main.go main_test.go >"$base/qa.json" 2>"$base/qa.err"
  jq -se '
    all(.[]; .Action!="fail" and .Action!="skip") and
    .[-1].Action=="pass" and .[-1].Test==null and
    ([.[] | select(.Action=="pass" and .Test!=null) | .Test] | sort) ==
      ["TestMethod", "TestReadiness", "TestUnknown"]' "$base/qa.json" >/dev/null
  echo '3 HTTP contract tests passed'
  sha256sum "$base/qa.json" | cut -d' ' -f1
fi
