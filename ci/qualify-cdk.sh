#!/usr/bin/env bash
# Compare local CloudFormation output only. No AWS account lookup,
# provider profile, Docker Hub base image or host mount is used.
set -euo pipefail
umask 022
test "${GITHUB_ACTIONS:-}" = true
test "$GITHUB_REF" = refs/heads/codex/readiness-review
test "$(git rev-parse HEAD)" = "$GITHUB_SHA"
# The CDK module is separate from the Go controller. Bind its exact
# inputs through the digest list embedded in the reviewed controller.
sha256sum --check --strict ci/qualify-cdk.sha256
export GOTOOLCHAIN=local GOWORK=off CGO_ENABLED=0
baseline=7bd95fb5ad60e56f5f80ec19dc9a39833e9de7f8
test "$(git rev-parse "$baseline:infra/cdk")" = 6b552587e227da78ad2d1693d239d22689a7ff16
git merge-base --is-ancestor "$baseline" "$GITHUB_SHA"
out=$(mktemp -d "$RUNNER_TEMP/cdk.XXXXXXXX")
node --version
go version
mkdir -p "$out/image/rootfs/usr/bin" "$out/image/rootfs/bin"
# Only the JSII runtime's executables and shared libraries enter the image.
install_tool() {
  local src dest
  src="$(readlink -f "$(command -v "$1")")"
  dest="$out/image/rootfs/$2"
  install -m 0555 "$src" "$dest"
  while read -r lib; do
    [[ "$lib" == /* && -f "$lib" ]]
    install -D -m 0555 "$lib" "$out/image/rootfs$lib"
  done < <(ldd "$src" | awk '/=> \// { print $3 } $1 ~ /^\// { print $1 }')
}
install_tool node usr/bin/node
install_tool env usr/bin/env
install_tool sh bin/sh
install_tool tar bin/tar
install_tool gzip bin/gzip
cat >"$out/image/Dockerfile" <<'EOF'
FROM scratch
COPY rootfs/ /
ENV HOME=/tmp PATH=/usr/bin:/bin AWS_EC2_METADATA_DISABLED=true CDK_DISABLE_VERSION_CHECK=true
USER 65532:65532
ENTRYPOINT ["/cdk.test"]
EOF
run_test() {
  docker run --pull=never --rm --network=none --ipc=none --read-only --cap-drop=ALL \
    --security-opt=no-new-privileges=true --pids-limit=96 --cpus=2 --memory=2048m --memory-swap=2048m \
    --tmpfs /tmp:rw,nosuid,nodev,noexec,mode=1777,size=805306368 "$image" \
    -test.count=1 -test.timeout=90s -test.v -test.run "^$1$"
}
for revision in "$baseline" "$GITHUB_SHA"; do
  dst="$out/$revision"
  mkdir "$dst"
  git archive "$revision:infra/cdk" | tar -xC "$dst"
  cp ci/qualify-template.go.txt "$dst/qualification_test.go"
  (
    cd "$dst"
    sha256sum go.mod go.sum > "$out/module.sha256"
    go mod download
    go mod verify
    sha256sum --check --strict "$out/module.sha256"
    export GOPROXY=off
    go vet -mod=readonly ./...
    go test -c -mod=readonly -trimpath -buildvcs=false -o "$out/image/rootfs/cdk.test" .
  )
  image=$(docker build --network=none --pull=false -q "$out/image")
  [[ $image =~ ^sha256:[0-9a-f]{64}$ ]]
  if [[ $revision == "$GITHUB_SHA" ]]; then
    run_test TestEvidenceStack | tee "$out/contracts.log"
    grep -q '^--- PASS: TestEvidenceStack ' "$out/contracts.log"
    run_test TestOfflineRuntime | tee "$out/runtime.log" | grep -v '_PLAN_BYTES='
    grep -q '^--- PASS: TestOfflineRuntime ' "$out/runtime.log"
    install -d -m 0700 "$RUNNER_TEMP/plans"
    for plan in CHECK SERVICE; do
      expected=$(sed -n "s/^MINKA_${plan}_PLAN_SHA256=//p" "$out/runtime.log")
      [[ $expected =~ ^[0-9a-f]{64}$ ]]
      name="review-$plan.template.json"
      sed -n "s/^MINKA_${plan}_PLAN_BYTES=//p" "$out/runtime.log" | base64 --decode > "$RUNNER_TEMP/plans/$name"
      printf '%s  %s\n' "$expected" "$name" >> "$RUNNER_TEMP/plans/SHA256SUMS"
    done
    (cd "$RUNNER_TEMP/plans"; sha256sum --check --strict SHA256SUMS)
    diff -u ci/qualify-plans.sha256 "$RUNNER_TEMP/plans/SHA256SUMS"
    # The installed review experience must carry the exact inert output.
    for name in review-CHECK.template.json review-SERVICE.template.json; do
      cmp "ci/plans/$name" "$RUNNER_TEMP/plans/$name"
    done
    printf '%s\n' "$GITHUB_SHA" > "$RUNNER_TEMP/plans/controller-commit.txt"
  fi
  run_test TestOfflineTemplate | tee "$dst/test.log"
  grep -q '^--- PASS: TestOfflineTemplate ' "$dst/test.log"
  grep '^MINKA_TEMPLATE_SHA256=[0-9a-f]\{64\}$' "$dst/test.log" >"$dst/digest"
  test "$(wc -l <"$dst/digest")" = 1
done
diff -u "$out/$baseline/digest" "$out/$GITHUB_SHA/digest"
echo "Template unchanged at $GITHUB_SHA against $baseline. No account diff, no deployment."
