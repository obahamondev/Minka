#!/usr/bin/env bash
# The checkout and this script are bound before any candidate bytes are copied.
# Nothing from the candidate is evaluated by the runner shell.
set -euo pipefail
export LC_ALL=C GOTOOLCHAIN=local GOWORK=off GOENV=off GOTELEMETRY=off GOPROXY=off
test "$#" -eq 1
case "$1" in bind|build|qa) ;; *) exit 2 ;; esac
test "${GITHUB_ACTIONS:-}" = true
test "$RUNNER_ENVIRONMENT" = github-hosted
test "$GITHUB_REPOSITORY" = obahamondev/Minka
test "$GITHUB_EVENT_NAME" = push
[[ "$GITHUB_REF_NAME" =~ ^experimental/cat-18-[A-Za-z0-9][A-Za-z0-9._-]{0,79}$ ]]
[[ "$GITHUB_SHA" =~ ^[0-9a-f]{40}$ ]]
test "$(git rev-parse HEAD)" = "$GITHUB_SHA"
test "$(git rev-list --parents -n 1 HEAD | wc -w)" -eq 2
parent="$(git rev-parse HEAD^)"
if [[ "$PUSH_BEFORE" != 0000000000000000000000000000000000000000 ]]; then
  test "$PUSH_BEFORE" = "$parent"
fi
prefix=pilots/CAT-18
test -z "$(git ls-tree "$parent" -- "$prefix")"
files=(
  go.mod
  vercel.json
  main.go
  internal/cataloghost/host.go
  internal/catalogkit/service.go
  supabase/migrations/20261229063118_catalog_items.sql
  supabase/migrations/20261229063137_catalog_storage.sql
  catalog.go
  public/index.html
  public/app.js
  public/theme.css
)
expected="$(printf 'A\tpilots/CAT-18/%s\n' "${files[@]}" | sort)"
actual="$(git diff --no-renames --name-status "$parent" HEAD | sort)"
test "$actual" = "$expected"
for name in "${files[@]}"; do
  path="$prefix/$name"
  test "$(git ls-tree HEAD -- "$path" | cut -d' ' -f1)" = 100644
  test -f "$path"
  test ! -L "$path"
  size="$(stat -c%s "$path")"
  test "$size" -gt 0
  test "$size" -le 524288
  test "$(git hash-object --no-filters "$path")" = "$(git rev-parse "HEAD:$path")"
done
if [[ "$1" == bind ]]; then
  printf 'Candidate %s, single parent %s\n' "$GITHUB_SHA" "$parent"
  (cd "$prefix" && sha256sum -- "${files[@]}")
  exit 0
fi

test "$(go env GOVERSION)" = go1.26.12
base="$(mktemp -d "$RUNNER_TEMP/cat18.XXXXXXXX")"
mkdir "$base/go" "$base/src"
cp ci/testdata/containment/Dockerfile "$base/"
for name in "${files[@]}"; do
  install -D -m 0444 "$prefix/$name" "$base/src/$name"
done
if [[ "$1" == qa ]]; then
  install -m 0444 ci/testdata/cat18/catalog_test.go "$base/src/catalog_test.go"
fi
goroot="$(go env GOROOT)"
for part in bin pkg src lib VERSION go.env; do cp -R "$goroot/$part" "$base/go/"; done
image="$(docker build --network=none --pull=false -q "$base")"
[[ "$image" =~ ^sha256:[0-9a-f]{64}$ ]]

isolated_go() {
  docker run --rm --pull=never --read-only --network none --ipc none --log-driver none \
    --cap-drop ALL --security-opt no-new-privileges=true --user 65532:65532 \
    --cpus=2 --pids-limit=96 --memory=1024m --memory-swap=1024m \
    --tmpfs /tmp:rw,nosuid,nodev,exec,mode=1777,size=536870912 \
    --ulimit nofile=256:256 --ulimit fsize=67108864:67108864 "$image" "$@"
}

# Capture bounded, private diagnostics. Only static results reach Actions.
ulimit -f 8192
if [[ "$1" == build ]]; then
  isolated_go build -buildvcs=false -trimpath -mod=readonly -o /tmp/catalog . >"$base/build.log" 2>&1
  echo 'Offline catalog build succeeded'
else
  isolated_go test -json -buildvcs=false -mod=readonly -count=1 -timeout=20s . >"$base/qa.json" 2>"$base/qa.err"
  jq -se '
    all(.[]; .Action!="fail" and .Action!="skip") and
    .[-1].Action=="pass" and .[-1].Test==null and
    ([.[] | select(.Action=="pass" and .Test!=null) | .Test] | sort) ==
      ["TestCAT18Dispatch","TestCAT18Errors","TestCAT18Home","TestCAT18Ready","TestCAT18Unauthorized","TestCAT18Unknown"]' \
      "$base/qa.json" >/dev/null 2>"$base/parse.log"
  echo 'Six offline HTTP and dispatch checks passed'
  sha256sum "$base/qa.json" | cut -d' ' -f1
fi
