#!/bin/bash
# Native local rehearsal only. Keep the controller independent of the login shell.
set -euo pipefail
umask 077
export PATH="/usr/bin:/bin:/usr/sbin:/sbin:/opt/homebrew/bin:/usr/local/bin"
unset CDPATH
cd -P -- "$(/usr/bin/dirname "$0")"
fail() { printf 'Minka · %s\n' "$1" >&2; exit 1; }
[[ "$#" -le 1 && ! -L bin && ! -L SHA256SUMS && -s SHA256SUMS ]] || fail 'Invalid package or arguments / Paquete o argumentos inválidos'
[[ "$(/usr/bin/uname -m)" = arm64 && "$(/usr/bin/uname -s)" = Darwin ]] || fail 'Apple Silicon required / Requiere Apple Silicon'
for f in bin/minka bin/MinkaDesk; do
 [[ -f "$f" && -x "$f" && ! -L "$f" ]] || fail 'Check executable permissions / Verifica los permisos de ejecución'
 /usr/bin/codesign --verify --strict "$f"
done
/usr/bin/shasum -a 256 -c SHA256SUMS >/dev/null || fail 'Integrity error. Reopen the original package / Error de integridad. Abre el paquete original'
case "${1:-}" in
 --verify) ./bin/minka local -inspect | /usr/bin/cmp -s - evidence.json || fail 'Evidence mismatch / Evidencia inconsistente'
           exec ./bin/minka version ;;
 --check)
  root="$(/usr/bin/mktemp -d "${TMPDIR:-/tmp}/minka-local-check-XXXXXXXX")"
  printf 'Synthetic self-check / Autoprueba sintética\n%s\n' "$root"
  args=(-presentation-check)
  ;;
 --fresh)
  root="$(/usr/bin/mktemp -d "${TMPDIR:-/tmp}/minka-local-fresh-XXXXXXXX")"
  printf 'Temporary session / Sesión temporal\n%s\n' "$root"
  args=()
  ;;
 "")
  root="$HOME/Library/Application Support/Minka Local"
  args=()
  [[ -d "$HOME/Library/Application Support" ]] || fail 'User folder unavailable / Carpeta de usuario no disponible'
  ;;
 *) fail 'Options / Opciones: --verify | --check | --fresh' ;;
esac
[[ ! -L "$root" ]] || fail 'Unsafe state directory / Directorio de datos no seguro'
printf 'Minka · ⌘1 Creator · ⌘2 Reviewer · ⌘Q Quit / Salir\n'
# One pinned official compiler. No installation, package manager, persistent
# environment, shell profile, personal Go cache or dependency download.
archive="$PWD/bin/go1.26.12.darwin-arm64.tar.gz"
hash=8b4ad658d0e26c675a8ea1577dd19720e0abaa71d1b74745fb780e271889674d
[[ -f "$archive" && ! -L "$archive" && "$(/usr/bin/shasum -a 256 "$archive" | cut -d' ' -f1)" = "$hash" ]] || fail 'Compiler integrity / Integridad del compilador'
runtime="$(/usr/bin/mktemp -d "${TMPDIR:-/tmp}/minka-go-XXXXXXXX")"
cleanup() {
  [[ "$runtime" = /*/minka-go-???????? && ! -L "$runtime" ]] || return 1
  /bin/rm -rf -- "$runtime"
}
trap cleanup EXIT
/usr/bin/tar -xzf "$archive" -C "$runtime"
/usr/bin/env -i HOME="$HOME" TMPDIR="${TMPDIR:-/tmp}" USER="${USER:-}" LOGNAME="${LOGNAME:-}" \
  LANG=en_US.UTF-8 PATH="$runtime/go/bin:/usr/bin:/bin:/usr/sbin:/sbin" \
  "$PWD/bin/minka" local -state "$root" ${args[@]+"${args[@]}"}
