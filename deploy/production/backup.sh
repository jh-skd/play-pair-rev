#!/bin/sh
set -eu
umask 077

deploy_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
env_file=${PRODUCTION_ENV_FILE:-"$deploy_dir/../../.env.production"}
release_file=${PRODUCTION_RELEASE_FILE:-"$deploy_dir/../../.env.release"}
compose_file="$deploy_dir/compose.yaml"
backup_dir=${BACKUP_DIR:-"$HOME/play-pair-backups"}

fail() {
  echo "backup: $*" >&2
  exit 1
}

compose() {
  if [ -r "$release_file" ]; then
    docker compose --env-file "$env_file" --env-file "$release_file" -f "$compose_file" "$@"
  else
    docker compose --env-file "$env_file" -f "$compose_file" "$@"
  fi
}

test -r "$env_file" || fail "production env file is not readable: $env_file"
mkdir -p "$backup_dir"

timestamp=$(date -u +%Y%m%dT%H%M%SZ)
backup_file="$backup_dir/play-pair-$timestamp-$$.dump"
partial_file="$backup_dir/.play-pair-$timestamp-$$.dump.partial"

cleanup() {
  rm -f "$partial_file"
}
trap cleanup EXIT
trap 'exit 130' HUP INT TERM

compose exec -T db sh -eu -c \
  'pg_dump --username="$POSTGRES_USER" --dbname="$POSTGRES_DB" --format=custom --compress=9' \
  > "$partial_file"

test -s "$partial_file" || fail "pg_dump produced an empty archive"
mv "$partial_file" "$backup_file"
printf '%s\n' "$backup_file"
