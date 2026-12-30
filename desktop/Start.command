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
 --verify) exec ./bin/minka version ;;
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
exec /usr/bin/env -i HOME="$HOME" TMPDIR="${TMPDIR:-/tmp}" USER="${USER:-}" LOGNAME="${LOGNAME:-}" \
  LANG=en_US.UTF-8 PATH="/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin" \
  "$PWD/bin/minka" local -state "$root" ${args[@]+"${args[@]}"}
