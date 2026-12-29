#!/usr/bin/env bash
# A check-only local image. No login, registry, privileged mode or host mount.
set -euo pipefail
bash ci/prepare-operator.sh
head="$(git rev-parse HEAD)"
test "$head" = "$GITHUB_SHA"
bin/minka version | jq -e '.modified == false'
GOPROXY=off GOTOOLCHAIN=local go run -mod=readonly ci/check-console.go -operator ./bin/minka
image="minka-check:$head"
docker build --pull=false --network=none --tag "$image" .
test "$(docker image inspect --format '{{.Config.User}}' "$image")" = '65532:65532'
run_operator() {
  docker run --rm --read-only --network=none --cap-drop ALL \
    --security-opt=no-new-privileges --pids-limit=64 --memory=128m --cpus=1 \
    "$image" "$@"
}
run_operator version | jq -e --arg head "$head" '.commit == $head and .modified == false and .os == "linux"'
test "$(run_operator validate)" = "$(bin/minka validate)"
echo "Offline operator image verified at $head"
