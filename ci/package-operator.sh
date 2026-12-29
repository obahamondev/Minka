#!/usr/bin/env bash
# Assemble a private native handoff from a clean checkout. This is never
# invoked by a deployment job. Prepare locked modules and frontend first.
# Keep the lookup inside the entry point pinned by the native CI receipt.
install_go_license() {
  node - "$@" <<'NODE'
const fs = require('node:fs')
const { createHash } = require('node:crypto')
const [host, root, target] = process.argv.slice(2)
const dir = fs.realpathSync(root)
const brew = /\/Cellar\/go(?:@\d+\.\d+)?\/\d+\.\d+(?:\.\d+)?(?:_\d+)?\/libexec$/
let file = dir + '/LICENSE'
if (host.startsWith('darwin-') && brew.test(dir) && !fs.lstatSync(file, { throwIfNoEntry: false }))
  file = dir + '/../LICENSE'
const fd = fs.openSync(file, fs.constants.O_RDONLY | fs.constants.O_NOFOLLOW | fs.constants.O_NONBLOCK)
const stat = fs.fstatSync(fd)
if (!stat.isFile() || stat.size !== 1453) throw Error('Missing or invalid Go license')
const bytes = fs.readFileSync(fd)
fs.closeSync(fd)
if (createHash('sha256').update(bytes).digest('hex') !== '911f8f5782931320f5b8d1160a76365b83aea6447ee6c04fa6d5591467db9dad')
  throw Error('Unrecognized Go license. Review the toolchain notice before packaging.')
fs.writeFileSync(target, bytes, { flag: 'wx', mode: 0o600 })
NODE
}
# Tests source this function without building or publishing a package.
[[ ${BASH_SOURCE[0]} == "$0" ]] || return 0

set -euo pipefail
umask 077
export GOWORK=off GOTOOLCHAIN=local GOPROXY=off
if (( $# != 0 )); then
  if (( $# < 2 || $# > 4 )); then
    echo 'Usage: bash ci/package-operator.sh [RUN BRANCH [BROWSER_RUN [MACOS_RUN]]]' >&2
    exit 2
  fi
  case "$2" in
    codex/core-fixture) test "$#" -eq 2 ;;
    codex/product-integration|codex/readiness-review) ;;
    *) echo 'Unrecognized CI branch' >&2; exit 2 ;;
  esac
  for id in "$1" "${3-1}" "${4-1}"; do [[ "$id" =~ ^[1-9][0-9]{0,17}$ ]]; done
fi
test -z "$(git status --porcelain --untracked-files=normal)"
host="$(go env GOHOSTOS)-$(go env GOHOSTARCH)"
test "$host" = "$(go env GOOS)-$(go env GOARCH)"
tags='netgo,osusergo,sqlite_omit_load_extension'
case "$host" in
  linux-amd64)
    test -r /usr/share/doc/libc6/copyright
    test -r /usr/share/common-licenses/LGPL-2.1 ;;
  darwin-arm64|darwin-amd64)
    tags=sqlite_omit_load_extension
    test "$(uname -s)" = Darwin
    xcrun --find clang >/dev/null
    command -v shasum >/dev/null ;;
  *) echo 'Use native Linux AMD64 or macOS with a C compiler' >&2; exit 1 ;;
esac
test ! -L bin
mkdir -p bin
head="$(git rev-parse HEAD)"
name="Minka-$host-${head:0:12}"
# A failed receipt lookup must not occupy the published package name.
final="bin/$name"
test ! -e "$final" && test ! -L "$final" || exit 1
test ! -e "$final.tar.gz" && test ! -L "$final.tar.gz" || exit 1
stage="$(mktemp -d bin/.operator-XXXXXXXX)"
out="$stage/$name"
mkdir "$out"
mkdir "$out/bin" "$out/testdata" "$out/notices" "$out/evidence"

test -d frontend/node_modules || { echo 'Install locked frontend dependencies first (see docs/operator-kit.es.md)' >&2; exit 1; }
test ! -L frontend/bundle
(cd frontend && NUXT_TELEMETRY_DISABLED=1 NITRO_TELEMETRY_DISABLED=1 npm_config_offline=true npm run build)
test -s frontend/bundle/index.html
test -s frontend/bundle/csp.json
install -m 0600 frontend/bundle/_minka/notices.json "$out/notices/browser.json"
if [[ "$host" == linux-amd64 ]]; then
  bash ci/prepare-operator.sh
  install -m 0700 bin/minka "$out/bin/minka"
else
  # This local build uses the system linker. No external signing identity,
  # Apple account, certificate installation or Gatekeeper change is needed.
  CGO_ENABLED=1 go build -buildvcs=true -mod=readonly -trimpath -tags "$tags" \
    -ldflags='-s -w' -o "$out/bin/minka" ./cmd/minka
fi
CGO_ENABLED=0 go build -buildvcs=false -mod=readonly -trimpath -ldflags='-s -w' -o "$out/bin/check" ci/check-console.go
# Verify the packaged observation command works outside the repository.
# No journal, worker, profile or account is needed to read its contract.
(
  cd "$out"
  capabilities="$(./bin/minka import-pilot -h)"
  for option in -catalog-state -destination-stdin -stage-zip -smoke-zip; do
    grep -F -- "$option" >/dev/null <<<"$capabilities"
  done
)
# Export the exact same standalone public viewer and report as the CLI.
"$out/bin/minka" evidence > "$out/evidence/pilot-42.json"
cmp internal/portable/history/pilot-42.json "$out/evidence/pilot-42.json"
"$out/bin/minka" evidence -out "$out/evidence/PILOT-42.html" > "$out/evidence/viewer.json"
cmp frontend/bundle/pilot-42.html "$out/evidence/PILOT-42.html"
"$out/bin/minka" evidence -verify-viewer-stdin < "$out/evidence/PILOT-42.html" > "$out/evidence/viewer-check.json"
grep -q -F "data-revision=\"$head\"" "$out/evidence/PILOT-42.html"
"$out/bin/minka" version > "$out/evidence/version.json"
node -e '
 const [path, head, host] = process.argv.slice(1)
 const v = JSON.parse(require("node:fs").readFileSync(path, "utf8"))
 if (v.modified !== false || v.commit !== head || v.os+"-"+v.arch !== host) process.exit(1)
' "$out/evidence/version.json" "$head" "$host"
if (( $# >= 2 )); then
  verify_suite_receipt() {
    local suite="$1" id="$2" branch="$3" receipt="$out/evidence/$1.json"
    "$out/bin/minka" ci -suite "$suite" -repo obahamondev/Minka -run "$id" \
      -sha "$head" -branch "$branch" > "$receipt"
    node -e '
      const [path, sha, suite, id] = process.argv.slice(1)
      const r = JSON.parse(require("node:fs").readFileSync(path, "utf8"))
      if (r.Conclusion !== "success" || r.SHA !== sha || r.Suite !== suite ||
          String(r.Run) !== id || r.Jobs.length !== (suite === "integration" ? 2 : 1)) process.exit(1)
    ' "$receipt" "$head" "$suite" "$id"
  }
  if [[ "$2" == codex/product-integration || "$2" == codex/readiness-review ]]; then
    verify_suite_receipt integration "$1" "$2"
    if (( $# >= 3 )); then verify_suite_receipt browser "$3" "$2"; fi
    if (( $# == 4 )); then verify_suite_receipt macos "$4" "$2"; fi
  else
    "$out/bin/minka" ci -protocol -repo obahamondev/Minka -run "$1" -sha "$head" -branch "$2" > "$out/evidence/development.json"
    node -e '
      const r = JSON.parse(require("node:fs").readFileSync(process.argv[1], "utf8"))
      if (r.Conclusion !== "success" || r.SHA !== process.argv[2]) process.exit(1)
    ' "$out/evidence/development.json" "$head"
  fi
fi

install -m 0600 testdata/catalog-{ticket,design,policy}.json "$out/testdata/"
# Hand off links to the exact tree in version.json, even on a review branch.
sed -e "s|github[.]com/obahamondev/Minka/blob/codex/product-integration|github.com/obahamondev/Minka/blob/$head|g" \
    -e "s|github[.]com/obahamondev/Minka/tree/codex/product-integration|github.com/obahamondev/Minka/tree/$head|g" \
    docs/operator-kit.es.md > "$out/LEEME.md"
grep -Fq "github.com/obahamondev/Minka/tree/$head" "$out/LEEME.md"
install -m 0600 internal/design/icons/NOTICE.md "$out/notices/html5.md"
install_go_license "$host" "$(go env GOROOT)" "$out/notices/Go.txt"
if [[ "$host" == linux-amd64 ]]; then
  install -m 0600 /usr/share/doc/libc6/copyright "$out/notices/libc.txt"
  install -m 0600 /usr/share/common-licenses/LGPL-2.1 "$out/notices/LGPL-2.1.txt"
fi

# Only linked modules contribute notices. No module cache paths or operator
# settings, environment, credentials, profiles or local state are included.
CGO_ENABLED=1 go list -mod=readonly -tags "$tags" -deps \
  -f '{{if .Module}}{{if not .Module.Main}}{{.Module.Path}} {{.Module.Version}} {{.Module.Dir}}{{end}}{{end}}' ./cmd/minka |
LC_ALL=C sort -u | while read -r module version path; do
  [[ -n "$module" ]] || continue
  [[ "$module" =~ ^[A-Za-z0-9./_-]+$ && "$version" =~ ^v[0-9A-Za-z.+_-]+$ ]]
  printf '%s %s\n' "$module" "$version" >> "$out/notices/modules.txt"
  prefix="${module//\//_}"
  install -m 0600 "$path/LICENSE" "$out/notices/$prefix-LICENSE.txt"
  if [[ -f "$path/NOTICE" ]]; then
    install -m 0600 "$path/NOTICE" "$out/notices/$prefix-NOTICE.txt"
  fi
done
test -s "$out/notices/modules.txt"
(cd "$out" && ./bin/check -require-ui -operator ./bin/minka > evidence/console.json)
node -e '
 const v = JSON.parse(require("node:fs").readFileSync(process.argv[1], "utf8"))
 if (v.operator_commit !== process.argv[2] || v.ui_verified !== true ||
     v.provider_turns !== 0 || v.verified_files !== 10 || v.tickets !== 1 ||
     v.live_design_event !== true || v.archive_verified !== true ||
     v.retired_session !== 401 || v.revoked_session !== 401 ||
     v.restored_session !== 401 || v.restored_same_design_and_run !== true ||
     v.intake_smoke?.ui_commit !== v.operator_commit || v.old_tls_refused !== true ||
     v.http_sample?.commit !== v.operator_commit || v.http_sample?.state !== "within_sample_limits" ||
     v.otlp_redaction_checked !== true || v.local_as_provider_refused !== true ||
     v.worker_authorized !== false || v.logged_out_export !== 401 || v.sse !== "resumed") process.exit(1)
' "$out/evidence/console.json" "$head"
if [[ "$host" == darwin-* ]]; then
  # Only locally built binaries. Do not redistribute an unsigned application
  # or create a machine-specific archive with local owner metadata.
  (
    cd "$out"
    find bin evidence notices testdata LEEME.md -type f | LC_ALL=C sort |
      while IFS= read -r f; do shasum -a 256 "$f"; done > SHA256SUMS
    shasum -a 256 -c SHA256SUMS >/dev/null
    cat evidence/console.json
  )
  mv -n "$out" bin/
  test ! -e "$out"
  rmdir "$stage"
  printf 'Private native folder verified: %s\n' "$final"
  exit 0
fi
(
  cd "$out"
  find bin evidence notices testdata LEEME.md -type f -print0 | LC_ALL=C sort -z | xargs -0 sha256sum > SHA256SUMS
  sha256sum --check --quiet SHA256SUMS
)
set -o noclobber
tar --sort=name --owner=0 --group=0 --numeric-owner --mtime="@$(git log -1 --format=%ct)" -C "$stage" -cf - "$name" | gzip -n > "$out.tar.gz"
mv -n "$out" bin/
test ! -e "$out"
mv -n "$out.tar.gz" bin/
test ! -e "$out.tar.gz"
rmdir "$stage"
sha256sum "$final.tar.gz"
