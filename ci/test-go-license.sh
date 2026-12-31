#!/usr/bin/env bash
set -euo pipefail
umask 077
source ci/package-operator.sh
export GOTOOLCHAIN=local GOWORK=off GOPROXY=off
tmp="$(mktemp -d)"
trap 'rm -rf -- "$tmp"' EXIT

# Use the installed Go notice, including when this test itself runs on Homebrew.
install_go_license "$(go env GOHOSTOS)-$(go env GOHOSTARCH)" "$(go env GOROOT)" "$tmp/original"
brew="$tmp/Cellar/go/1.27.4"
mkdir -p "$tmp/standard" "$brew/libexec" "$tmp/other/libexec"
cp "$tmp/original" "$tmp/standard/LICENSE"
cp "$tmp/original" "$brew/LICENSE"
ln -s "$brew" "$tmp/opt-go"
install_go_license linux-amd64 "$tmp/standard" "$tmp/linux"
install_go_license darwin-arm64 "$tmp/standard" "$tmp/mac"
install_go_license darwin-arm64 "$tmp/opt-go/libexec" "$tmp/homebrew"
for name in linux mac homebrew; do cmp "$tmp/original" "$tmp/$name"; done

denied() {
  if install_go_license "$1" "$2" "$tmp/bad" 2>/dev/null || [[ -e "$tmp/bad" ]]; then
    echo "Unexpected license accepted for $1 at $2" >&2
    exit 1
  fi
}
denied linux-amd64 "$brew/libexec"
denied darwin-arm64 "$tmp/other/libexec"
cp "$tmp/original" "$tmp/other/LICENSE"
denied darwin-arm64 "$tmp/other/libexec"
# A bad primary file cannot be hidden by a good parent. Keep the byte count.
sed '1s/^./X/' "$tmp/original" > "$brew/libexec/LICENSE"
denied darwin-arm64 "$brew/libexec"
mv "$brew/libexec/LICENSE" "$brew/LICENSE"
denied darwin-arm64 "$brew/libexec"
mv "$brew/LICENSE" "$tmp/altered"
denied darwin-arm64 "$brew/libexec"
ln -s "$tmp/original" "$brew/LICENSE"
denied darwin-arm64 "$brew/libexec"
echo 'Go license checks passed (standard, Homebrew, seven refusals)'
