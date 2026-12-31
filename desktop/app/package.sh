#!/bin/bash
# Assemble only a verified local controller. Never copy launcher scripts, user
# profiles, credentials, environment files, or demo sessions into the app.
set -euo pipefail
umask 077
cd "$(dirname "$0")/../.."
[[ "$(uname -sm)" == "Darwin arm64" && $# -eq 3 ]]
[[ -z "$(git status --porcelain --untracked-files=normal)" ]]
sha="$(git rev-parse HEAD)"
kit="$1"; output="$2"; expected="$3"
[[ "$kit" = /* && "$output" = /* && -d "$output" && ! -L "$output" && ! -L "$kit" ]]
[[ "$(/usr/bin/stat -f '%u:%Lp' "$output")" = "$(id -u):700" ]]
hash() { /usr/bin/shasum -a 256 "$1" | cut -d' ' -f1; }
test "$(hash "$kit/SHA256SUMS")" = "$expected"
( cd "$kit" && /usr/bin/shasum -a 256 -c SHA256SUMS >/dev/null )
controller="$(/usr/bin/plutil -extract commit raw "$kit/version.json")"
[[ "$controller" =~ ^[a-f0-9]{40}$ ]]
test "$(/usr/bin/plutil -extract os raw "$kit/version.json")" = darwin
test "$(/usr/bin/plutil -extract arch raw "$kit/version.json")" = arm64
test "$(/usr/bin/plutil -extract modified raw "$kit/version.json")" = false
test "$controller" = "$sha" || git diff --quiet "$controller" "$sha" -- . ':(exclude)desktop' ':(exclude)docs'
scratch="$(mktemp -d "$output/.build-XXXXXXXX")"
app="$scratch/Minka.app"
c="$app/Contents"
res="$c/Resources"
mkdir -p "$c/MacOS" "$c/Helpers" "$res/notices" "$scratch/Minka.iconset"
cp desktop/app/Info.plist "$c/"
/usr/bin/plutil -lint "$c/Info.plist"
settings=(-target arm64-apple-macos14.0 -swift-version 5 -j 2 -module-cache-path "$output/cache")
xcrun swiftc "${settings[@]}" -framework AppKit desktop/app/Icon.swift -o "$scratch/DrawIcon"
"$scratch/DrawIcon" "$scratch/Minka.iconset"
iconutil -c icns -o "$res/Minka.icns" "$scratch/Minka.iconset"
xcrun clang -arch arm64 -Wall -Wextra -Werror -Os -mmacosx-version-min=14.0 desktop/app/Guardian.c -o "$c/Helpers/MinkaGuardian"
xcrun swiftc "${settings[@]}" -D MINKA_BUNDLE -parse-as-library -O -warnings-as-errors \
  -framework AppKit -framework Security -framework WebKit \
  desktop/MinkaDesk.swift desktop/Rehearsal.swift desktop/app/{Runtime,Studio,Menus,Proof}.swift -o "$c/MacOS/Minka"
install -m 0700 "$kit/bin/minka" "$c/Helpers/minka"
install -m 0600 "$kit/bin/go1.26.12.darwin-arm64.tar.gz" "$res/go.tar.gz"
test "$(hash "$res/go.tar.gz")" = 8b4ad658d0e26c675a8ea1577dd19720e0abaa71d1b74745fb780e271889674d
install -m 0600 frontend/app/assets/architecture/NOTICE.md "$res/notices/AWS-icons.md"
for file in "$kit"/notices/*; do
  [[ -f "$file" && ! -L "$file" ]]
  install -m 0600 "$file" "$res/notices/"
done
codesign --force --sign - --timestamp=none -i dev.minka.studio.local.guardian "$c/Helpers/MinkaGuardian"
for file in "$c"/Helpers/*; do
  codesign --verify --strict "$file"
  test "$(lipo -archs "$file")" = arm64
done
printf '{"desktop":"%s","controller":"%s","binary":"%s","guardian":"%s"}\n' \
 "$sha" "$controller" "$(hash "$c/Helpers/minka")" "$(hash "$c/Helpers/MinkaGuardian")" > "$res/Runtime.json"
test "$(hash "$c/Helpers/minka")" = "$(hash "$kit/bin/minka")"
test "$(lipo -archs "$c/MacOS/Minka")" = arm64
codesign --force --sign - --timestamp=none "$app"
codesign --verify --deep --strict --verbose=2 "$app"
test ! -e "$output/Minka.app" && test ! -L "$output/Minka.app"
mv -n "$app" "$output/"
test ! -e "$app"
cat "$output/Minka.app/Contents/Resources/Runtime.json"
