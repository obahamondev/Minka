#!/usr/bin/env bash
# Assemble a private Linux handoff from a clean checkout. This is never
# invoked by a deployment job. Prepare locked modules and frontend first.
set -euo pipefail
umask 077
export GOWORK=off GOTOOLCHAIN=local GOPROXY=off
test "$#" -eq 0 || test "$#" -eq 2
test -z "$(git status --porcelain --untracked-files=normal)"
test "$(go env GOOS)" = linux
test "$(go env GOARCH)" = amd64
test -r /usr/share/doc/libc6/copyright
test -r /usr/share/common-licenses/LGPL-2.1
test ! -L bin
mkdir -p bin
head="$(git rev-parse HEAD)"
name="Minka-linux-amd64-${head:0:12}"
out="bin/$name"
test ! -e "$out.tar.gz" && test ! -L "$out.tar.gz" || exit 1
mkdir "$out"
mkdir "$out/bin" "$out/testdata" "$out/notices" "$out/evidence"

test -d frontend/node_modules || { echo 'Install locked frontend dependencies first (see docs/operator-kit.es.md)' >&2; exit 1; }
test ! -L frontend/bundle
(cd frontend && NUXT_TELEMETRY_DISABLED=1 NITRO_TELEMETRY_DISABLED=1 npm_config_offline=true npm run build)
test -s frontend/bundle/index.html
test -s frontend/bundle/csp.json
install -m 0600 frontend/bundle/_minka/notices.json "$out/notices/browser.json"
bash ci/prepare-operator.sh
install -m 0700 bin/minka "$out/bin/minka"
CGO_ENABLED=0 go build -buildvcs=false -mod=readonly -trimpath -ldflags='-s -w' -o "$out/bin/check" ci/check-console.go
"$out/bin/minka" version > "$out/evidence/version.json"
jq -e --arg sha "$head" '.modified == false and .commit == $sha' "$out/evidence/version.json" >/dev/null
if (( $# == 2 )); then
  [[ "$1" =~ ^[0-9]+$ ]]
  "$out/bin/minka" ci -protocol -repo obahamondev/Minka -run "$1" -sha "$head" -branch "$2" > "$out/evidence/development.json"
  jq -e --arg sha "$head" '.Conclusion == "success" and .SHA == $sha' "$out/evidence/development.json" >/dev/null
fi

install -m 0600 testdata/catalog-{ticket,design,policy}.json "$out/testdata/"
install -m 0600 docs/operator-kit.es.md "$out/LEEME.md"
install -m 0600 internal/design/icons/NOTICE.md "$out/notices/html5.md"
install -m 0600 "$(go env GOROOT)/LICENSE" "$out/notices/Go.txt"
install -m 0600 /usr/share/doc/libc6/copyright "$out/notices/libc.txt"
install -m 0600 /usr/share/common-licenses/LGPL-2.1 "$out/notices/LGPL-2.1.txt"

# Only linked modules contribute notices. No module cache paths or operator
# settings, environment, credentials, profiles or local state are included.
CGO_ENABLED=1 go list -mod=readonly -tags 'netgo,osusergo,sqlite_omit_load_extension' -deps \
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
jq -e --arg sha "$head" '.operator_commit==$sha and .ui_verified and .provider_turns==0 and .verified_files==10' "$out/evidence/console.json" >/dev/null
(
  cd "$out"
  find bin evidence notices testdata LEEME.md -type f -print0 | LC_ALL=C sort -z | xargs -0 sha256sum > SHA256SUMS
  sha256sum --check --quiet SHA256SUMS
)
set -o noclobber
tar --sort=name --owner=0 --group=0 --numeric-owner --mtime="@$(git log -1 --format=%ct)" -C bin -cf - "$name" | gzip -n > "$out.tar.gz"
sha256sum "$out.tar.gz"
