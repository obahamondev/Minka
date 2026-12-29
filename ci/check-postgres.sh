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
printf '%s\n' 'local postgres minka trust' 'hostssl postgres minka 127.0.0.1/32 cert' > "$base/data/pg_hba.conf"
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
