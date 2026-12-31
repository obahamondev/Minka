#!/bin/bash
# Personal native distribution. Build on the target Mac, with no signing account.
# Prepare a locked Nuxt bundle and Go modules from the clean revision first.
set -euo pipefail
umask 077
export GOENV=off GOWORK=off GOFLAGS=-mod=readonly GOTOOLCHAIN=local GOPROXY=off GOTELEMETRY=off
export NUXT_TELEMETRY_DISABLED=1 NITRO_TELEMETRY_DISABLED=1
[[ "$#" -ge 2 && "$#" -le 3 && "$1" = /* && -d "$1" && ! -L "$1" ]] || { echo 'Usage: bash desktop/build.sh /private/output-folder /official/go1.26.12.darwin-arm64.tar.gz [/private/public-checks.json]'; exit 2; }
compiler="$2"
hash=8b4ad658d0e26c675a8ea1577dd19720e0abaa71d1b74745fb780e271889674d
[[ "$compiler" = /* && -f "$compiler" && ! -L "$compiler" && "$(shasum -a 256 "$compiler" | cut -d' ' -f1)" = "$hash" ]]
outdir="$(cd "$1" && pwd -P)"
test "$(/usr/bin/stat -f '%u:%Lp' "$outdir")" = "$(id -u):700"
cd "$(dirname "$0")/.."
[[ "$(uname -s)-$(uname -m)" = Darwin-arm64 ]]
test -z "$(git status --porcelain --untracked-files=normal)"
sha="$(git rev-parse HEAD)"
name="Minka-Mac-${sha:0:12}"
test ! -e "$outdir/$name" && test ! -L "$outdir/$name"
test ! -e "$outdir/$name.zip" && test ! -L "$outdir/$name.zip"
test ! -L frontend/bundle
node -e '
  const fs=require("node:fs")
  const latest=JSON.parse(fs.readFileSync("frontend/bundle/_minka/builds/latest.json"))
  if(latest.id!==process.argv[1] || !fs.readFileSync("frontend/bundle/index.html","utf8").includes(latest.id))
    throw Error("Build the locked Nuxt UI from the same clean revision")
' "$sha"
stage="$(mktemp -d "$outdir/.native-XXXXXXXX")"
out="$stage/$name"
mkdir "$out" "$out/bin" "$out/notices"
install -m 0600 "$compiler" "$out/bin/go1.26.12.darwin-arm64.tar.gz"
test "$(shasum -a 256 "$out/bin/go1.26.12.darwin-arm64.tar.gz" | cut -d' ' -f1)" = "$hash"
/usr/bin/tar -xzf "$out/bin/go1.26.12.darwin-arm64.tar.gz" -C "$stage"
export PATH="$stage/go/bin:$PATH" GOROOT="$stage/go"
test "$(go env GOVERSION)" = go1.26.12
test "$(go env GOOS)-$(go env GOARCH)" = darwin-arm64
archive=""
if [[ $# -eq 3 ]]; then
  [[ "$3" = /* && -f "$3" && ! -L "$3" && "$(wc -c < "$3")" -lt 24576 ]]
  archive="$(/usr/bin/base64 -i "$3" | tr -d '\r\n')"
  [[ "$archive" =~ ^[A-Za-z0-9+/]+=*$ ]]
fi
xcrun swiftc -parse-as-library -swift-version 5 -target arm64-apple-macos14.0 -j 2 \
  -module-cache-path "$stage/swift-cache" -O -framework Security -framework AppKit -framework WebKit \
  desktop/MinkaDesk.swift desktop/Rehearsal.swift -o "$out/bin/MinkaDesk"
digest="$(shasum -a 256 "$out/bin/MinkaDesk" | cut -d' ' -f1)"
CGO_ENABLED=1 go build -p 2 -buildvcs=true -mod=readonly -trimpath -tags sqlite_omit_load_extension \
  -ldflags="-s -w -X=github.com/obahamondev/Minka/internal/localrun.ShellHash=sha256:$digest -X=github.com/obahamondev/Minka/internal/localrun.HostedArchive=$archive" \
  -o "$out/bin/minka" ./cmd/minka
for f in minka MinkaDesk; do
  chmod 0700 "$out/bin/$f"
  codesign --verify --strict "$out/bin/$f"
done
"$out/bin/minka" version > "$out/version.json"
"$out/bin/minka" local -inspect > "$out/evidence.json"
if [[ -n "$archive" ]]; then
  node -e 'const doc=JSON.parse(require("node:fs").readFileSync(process.argv[1]))
  if(doc.qualification?.SHA!==process.argv[2]||!doc.validation?.manifest||
     !doc.service?.manifest||doc.service.manifest===doc.validation.manifest||doc.service?.stopped!==true||
     doc.service?.network!=="none"||doc.service?.release_authorized!==false||doc.live_verified!==false||doc.cloud_authorized!==false)process.exit(1)' "$out/evidence.json" "$sha"
fi
node -e '
 const v=JSON.parse(require("node:fs").readFileSync(process.argv[1]))
 if(v.modified!==false||v.commit!==process.argv[2]||v.os!=="darwin"||v.arch!=="arm64"||v.go!==process.argv[3])
    throw Error("Wrong native build")
' "$out/version.json" "$sha" "$(go env GOVERSION)"
install -m 0700 desktop/Start.command "$out/Start.command"
install -m 0700 desktop/GitHub.command "$out/GitHub.command"
install -m 0600 desktop/reader.py "$out/bin/reader.py"
install -m 0600 desktop/START.md "$out/START.md"
install -m 0600 frontend/bundle/_minka/notices.json "$out/notices/browser.json"
install -m 0600 internal/design/icons/NOTICE.md "$out/notices/html5.md"
source ci/package-operator.sh
install_go_license darwin-arm64 "$(go env GOROOT)" "$out/notices/Go.txt"
CGO_ENABLED=1 go list -mod=readonly -tags sqlite_omit_load_extension -deps \
  -f '{{if .Module}}{{if not .Module.Main}}{{.Module.Path}} {{.Module.Version}} {{.Module.Dir}}{{end}}{{end}}' ./cmd/minka |
LC_ALL=C sort -u | while read -r module version path; do
  [[ -n "$module" ]] || continue
  [[ "$module" =~ ^[A-Za-z0-9./_-]+$ && "$version" =~ ^v[0-9A-Za-z.+_-]+$ ]]
  printf '%s %s\n' "$module" "$version" >> "$out/notices/modules.txt"
  prefix="${module//\//_}"
  install -m 0600 "$path/LICENSE" "$out/notices/$prefix-LICENSE.txt"
  if [[ -f "$path/NOTICE" ]]; then install -m 0600 "$path/NOTICE" "$out/notices/$prefix-NOTICE.txt"; fi
done
test -s "$out/notices/modules.txt"
test -z "$(git status --porcelain --untracked-files=normal)"
(
 cd "$out"
 find bin notices START.md Start.command GitHub.command version.json evidence.json -type f | LC_ALL=C sort |
   while IFS= read -r f; do shasum -a 256 "$f"; done > SHA256SUMS
 bash Start.command --verify
)
# No Finder metadata, user IDs, state database, launch grant or secret in the zip.
(
 cd "$stage"
 /usr/bin/zip -Xq -r "$name.zip" "$name"
)
mv -n "$out" "$outdir/"
mv -n "$stage/$name.zip" "$outdir/"
test ! -e "$stage/$name.zip" && test ! -e "$out"
(cd "$outdir" && shasum -a 256 "$name.zip")
