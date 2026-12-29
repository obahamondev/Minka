#!/usr/bin/env bash
# CI-only ephemeral cluster in an unprivileged Linux runner. No provider
# account, existing database, public listener or system service is used.
set -euo pipefail
test "${GITHUB_ACTIONS:-}" = true
test "${RUNNER_OS:-}" = Linux
test "$(id -u)" -ne 0
umask 077
base="$(mktemp -d "${RUNNER_TEMP:?}/minka-db.XXXXXXXX")"
pg="$(pg_config --bindir)"
test -x "$pg/initdb"
port=$((52000 + RANDOM % 10000))
finish() {
  if [[ -f "$base/data/postmaster.pid" ]]; then
    "$pg/pg_ctl" -D "$base/data" -m fast -w stop >/dev/null
  fi
  if [[ "$base" == "$RUNNER_TEMP"/minka-db.* ]]; then
    rm -rf -- "$base"
  fi
}
trap finish EXIT
"$pg/initdb" -D "$base/data" -U minka --auth-local=trust --auth-host=reject --no-locale -E UTF8 >/dev/null
# A one-day loopback-only test certificate is privately held by this job.
# It is never exported as an artifact or registered with an external service.
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj '/CN=minka' \
  -addext 'subjectAltName=IP:127.0.0.1' -addext 'basicConstraints=critical,CA:true' \
  -keyout "$base/tls.key" -out "$base/tls.crt" >/dev/null 2>&1
chmod 0600 "$base/tls.key"
printf '%s\n' 'local postgres minka trust' 'hostssl postgres,minka_transfer minka 127.0.0.1/32 cert' > "$base/data/pg_hba.conf"
cat >> "$base/data/postgresql.conf" <<PGCONFIG
listen_addresses = '127.0.0.1'
port = $port
unix_socket_directories = '$base'
ssl = on
ssl_ca_file = '$base/tls.crt'
ssl_cert_file = '$base/tls.crt'
ssl_key_file = '$base/tls.key'
ssl_min_protocol_version = 'TLSv1.2'
PGCONFIG
"$pg/pg_ctl" -D "$base/data" -l "$base/postgres.log" -w start >/dev/null
export MINKA_TEST_EMPTY_POSTGRES="postgresql://minka@127.0.0.1:$port/postgres?sslmode=verify-full&sslrootcert=$base/tls.crt&sslcert=$base/tls.crt&sslkey=$base/tls.key&connect_timeout=5"
go test -mod=readonly -count=1 -timeout=90s -run '^(TestPostgresContract|TestStorageParity|TestHostedPostgres)$' -v ./internal/store

# One reviewed additive migration in this job's isolated database. No
# scripts or SQL from tickets, candidate checkouts or services are used.
"$pg/psql" -X -q -v ON_ERROR_STOP=1 -d "$MINKA_TEST_EMPTY_POSTGRES" -f ci/testdata/catalog/compatibility.sql
test "$("$pg/psql" -X -Atq -v ON_ERROR_STOP=1 -d "$MINKA_TEST_EMPTY_POSTGRES" -c "SELECT to_regnamespace('catalog_check') IS NULL AND NOT EXISTS (SELECT FROM pg_roles WHERE rolname='minka_read_compat')")" = t
echo 'PostgreSQL reader compatibility, RLS, least privilege and application-only rollback passed'

# Exercise the real operator commands against a second, empty TLS database.
# Only intake is recorded. No generator, model, registry or deployment runs.
"$pg/createdb" -h "$base" -p "$port" -U minka --maintenance-db=postgres minka_transfer
printf '%s\n' "${MINKA_TEST_EMPTY_POSTGRES/\/postgres\?/\/minka_transfer?}" > "$base/tls.profile"
cli="$base/minka"
go build -mod=readonly -trimpath -o "$cli" ./cmd/minka
jq '.native_id="migration-1" | .external_key="DB-1" | .title="Preserve durable history" | .description="Intake only"' testdata/health.json > "$base/item.json"
"$cli" run -state "$base/live" -ticket "$base/item.json" -until intake > "$base/entry"
id="$(jq -er .run_id "$base/entry")"
"$cli" audit -state "$base/live" -id "$id" > "$base/before"
"$cli" events -state "$base/live" -id "$id" > "$base/ledger"
"$cli" backup -state "$base/live" -out "$base/backup" > "$base/receipt"
proof="$(jq -er .ID "$base/receipt")"
migrate() {
  "$cli" migrate-postgres -from "$base/backup" -digest "$proof" -out "$1" -postgres "$base/tls.profile"
}
migrate "$base/converted" | jq -e --arg id "$proof" '.Origin==$id and .Runs==1'
read_target() {
  "$cli" "$1" -state "$base/converted" -postgres "$base/tls.profile" -id "$id"
}
read_target audit | cmp "$base/before" -
read_target events | cmp "$base/ledger" -
if migrate "$base/duplicate"; then exit 1; fi
if "$cli" list -state "$base/converted"; then exit 1; fi
read_target cancel
"$cli" backup -state "$base/converted" -postgres "$base/tls.profile" -out "$base/return" > "$base/return-id"
"$cli" restore -from "$base/return" -out "$base/recovered" -digest "$(jq -er .ID "$base/return-id")" > /dev/null
read_target events > "$base/after-pg"
"$cli" events -state "$base/recovered" -id "$id" | cmp "$base/after-pg" -
read_target audit > "$base/after-audit"
"$cli" audit -state "$base/recovered" -id "$id" | cmp "$base/after-audit" -
echo 'PostgreSQL backup restored in SQLite with all post-migration changes'
read_target audit | jq -e '.State=="canceled" and .Events==4 and .Manifests==1'
"$cli" audit -state "$base/live" -id "$id" | cmp "$base/before" -
echo 'PostgreSQL migration verified with identical original audit and event history'
