#!/bin/bash
# Private issue reader. No inherited profiles or global trust changes.
set -euo pipefail
umask 077
ulimit -c 0
export PATH=/usr/bin:/bin:/usr/sbin:/sbin
unset CDPATH
cd -P -- "$(/usr/bin/dirname "$0")"
[[ $# -eq 0 || ( $# -eq 1 && "$1" = --check ) ]] || exit 2
[[ "$(uname -sm)" = "Darwin arm64" && ! -L bin && ! -L SHA256SUMS && -s SHA256SUMS ]]
for f in bin/minka bin/MinkaDesk bin/reader.py; do
  [[ ! -L "$f" && -f "$f" ]]
done
/usr/bin/shasum -a 256 -c SHA256SUMS >/dev/null
for f in bin/minka bin/MinkaDesk; do /usr/bin/codesign --verify --strict "$f"; done
exec /usr/bin/env -i HOME="$HOME" PATH="$PATH" USER="$USER" LOGNAME="$LOGNAME" \
  TMPDIR="${TMPDIR:-/tmp}" LANG=en_US.UTF-8 /usr/bin/python3 -I -B bin/reader.py "$@"
