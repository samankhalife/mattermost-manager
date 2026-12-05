#!/bin/sh
set -eu

compose=${COMPOSE:-docker compose}
env_file=${GO_ENV_FILE:-.env.docker}
backup_dir=${BACKUP_DIR:-backups}
timestamp=$(date -u +%Y%m%dT%H%M%SZ)
file=${BACKUP_FILE:-$backup_dir/mattermost-manager-$timestamp.dump}

[ -f "$env_file" ] || { printf '%s\n' "Missing $env_file" >&2; exit 1; }
mkdir -p "$backup_dir"

$compose --env-file "$env_file" exec -T postgres sh -c \
  'PGPASSWORD="$POSTGRES_PASSWORD" pg_dump --format=custom --no-owner --username="$POSTGRES_USER" --dbname="$POSTGRES_DB"' > "$file"

[ -s "$file" ] || { rm -f "$file"; printf '%s\n' "Backup is empty" >&2; exit 1; }
printf '%s\n' "Backup written to $file"
