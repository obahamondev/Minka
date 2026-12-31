#!/usr/bin/env bash
# Test the two reviewed CAT-18 migrations in a fresh Linux PostgreSQL cluster.
# Nothing connects to a running service or downloads packages.
set -euo pipefail
umask 077
[[ "$(id -u)" != 0 ]] || { echo 'Run as a non-root user' >&2; exit 1; }
repo="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd -P)"
tests="$repo/ci/testdata/catalog-policies"
migrations="$repo/internal/catalogwork/supabase/migrations"
pg="${MINKA_PG_BINDIR:-}"
if [[ -z "$pg" ]]; then
  for bin in /usr/lib/postgresql/*/bin; do
    if [[ -x "$bin/initdb" && -x "$bin/psql" ]]; then pg="$bin"; fi
  done
fi
for bin in initdb postgres pg_ctl psql; do
  [[ "$pg" == /* && -x "$pg/$bin" ]] || {
    echo 'Provide MINKA_PG_BINDIR for a complete local PostgreSQL installation.' >&2
    exit 1
  }
done

# Private, short socket path. Do not inherit libpq settings, home directory,
# credentials, psql startup files or a connection to a developer's server.
parent="$(cd -- "${RUNNER_TEMP:-/tmp}" && pwd -P)"
[[ "$parent" =~ ^/[a-zA-Z0-9_./-]+$ && ${#parent} -lt 70 ]] || exit 1
base="$(mktemp -d "$parent/minka-cat.XXXXXXXX")"
run_pg() {
  env -i PATH="$pg:/usr/bin:/bin" HOME="$base" LC_ALL=C "$pg/$1" "${@:2}"
}
cleanup() {
  if [[ -f "$base/data/postmaster.pid" ]]; then
    run_pg pg_ctl -D "$base/data" -m fast -w -t 20 stop >/dev/null || return 1
  fi
  if [[ "$base" == "$parent"/minka-cat.* ]]; then rm -rf -- "$base"; fi
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
run_pg initdb -D "$base/data" -U catalog_setup --auth-local=trust --auth-host=reject --no-locale -E UTF8 >/dev/null
cat >> "$base/data/postgresql.conf" <<PGCONFIG
listen_addresses = ''
unix_socket_directories = '$base'
unix_socket_permissions = 0700
port = 5432
statement_timeout = '10s'
PGCONFIG
printf '%s\n' 'local postgres catalog_setup,authenticated,anon trust' > "$base/data/pg_hba.conf"
if ! run_pg pg_ctl -D "$base/data" -l "$base/postgres.log" -w -t 20 start >/dev/null; then
  tail -n 12 "$base/postgres.log" >&2
  exit 1
fi
[[ -S "$base/.s.PGSQL.5432" && "$(stat -c %a "$base")" == 700 ]]
check_sql() {
  local role="$1"
  shift
  run_pg psql -X -w -qAt -v ON_ERROR_STOP=1 -h "$base" -p 5432 -d postgres -U "$role" "$@"
}
run_pg postgres --version
check_sql catalog_setup --single-transaction \
  -f "$tests/fixture.sql" \
  -f "$migrations/20261229063118_catalog_items.sql" \
  -f "$migrations/20261229063137_catalog_storage.sql" \
  -f "$tests/grants.sql"
echo 'CAT-18 migrations, column grants, RLS and private bucket verified'
item="$(check_sql authenticated -f "$tests/owner.sql")"
[[ "$item" =~ ^[0-9a-f-]{36}$ ]]
echo 'Owner create, read, edit, private object and restricted writes verified'
check_sql authenticated -v item="$item" -v actor=second -f "$tests/denied.sql"
check_sql authenticated -v item="$item" -v actor=guest -f "$tests/denied.sql"
check_sql anon -v item="$item" -v actor=anon -f "$tests/denied.sql"
echo 'Second user, anonymous session and anonymous role denied'
check_sql catalog_setup -v item="$item" -f "$tests/audit.sql"
echo 'Original row and object preserved. No unrelated writes.'
