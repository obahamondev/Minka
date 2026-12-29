#!/usr/bin/env bash
# Compile the reviewed controller only. Resolve locked modules beforehand.
set -euo pipefail
export GOWORK=off GOTOOLCHAIN=local CGO_ENABLED=1 GOPROXY=off
test "$(go env GOOS)" = linux
test "$(go env GOVERSION)" = go1.26.12
test -f go.mod
test ! -L bin
mkdir -p bin
test ! -L bin/minka
go build -buildvcs=true -mod=readonly -trimpath \
  -tags 'netgo,osusergo,sqlite_omit_load_extension' \
  -ldflags '-s -w -linkmode=external -extldflags=-static' \
  -o bin/minka ./cmd/minka
headers="$(readelf -l bin/minka)"
if grep -q INTERP <<< "$headers"; then
  echo 'The operator binary requires a dynamic loader' >&2
  exit 1
fi
test "$(git rev-parse HEAD)" = "$(bin/minka version | jq -er .commit)"
sha256sum bin/minka
