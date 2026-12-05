#!/bin/sh
set -eu

compose=${COMPOSE:-docker compose}
env_file=${GO_ENV_FILE:-.env.docker}
file=${1:-}

[ -n "$file" ] || { printf '%s\n' "Usage: $0 BACKUP.dump" >&2; exit 2; }
[ -r "$file" ] || { printf '%s\n' "Backup is not readable: $file" >&2; exit 1; }
[ -f "$env_file" ] || { printf '%s\n' "Missing $env_file" >&2; exit 1; }
[ "${CONFIRM_RESTORE:-}" = "restore" ] || {
  printf '%s\n' "Restore replaces application database objects. Re-run with CONFIRM_RESTORE=restore." >&2
  exit 1
}

$compose --env-file "$env_file" stop api worker ingester processor
$compose --env-file "$env_file" exec -T postgres sh -c \
  'PGPASSWORD="$POSTGRES_PASSWORD" pg_restore --clean --if-exists --no-owner --exit-on-error --username="$POSTGRES_USER" --dbname="$POSTGRES_DB"' < "$file"
$compose --env-file "$env_file" run --rm schema-verify
printf '%s\n' "Restore completed. Start services with: make docker-up"
