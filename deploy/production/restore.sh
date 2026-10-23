#!/bin/sh
set -eu

deploy_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
env_file=${PRODUCTION_ENV_FILE:-"$deploy_dir/../../.env.production"}
release_file=${PRODUCTION_RELEASE_FILE:-"$deploy_dir/../../.env.release"}
compose_file="$deploy_dir/compose.yaml"

fail() {
  echo "restore: $*" >&2
  exit 1
}

test "$#" -eq 1 || fail "usage: RESTORE_CONFIRM=play-pair $0 <backup.dump>"
archive=$1
test -r "$archive" || fail "backup archive is not readable: $archive"
test "${RESTORE_CONFIRM:-}" = "play-pair" ||
  fail "set RESTORE_CONFIRM=play-pair to confirm the destructive restore"

compose() {
  docker compose --env-file "$env_file" --env-file "$release_file" -f "$compose_file" "$@"
}

test -r "$env_file" || fail "production env file is not readable: $env_file"
test -r "$release_file" || fail "production release file is not readable: $release_file"
compose exec -T db pg_restore --list < "$archive" > /dev/null

compose stop api web
compose exec -T db sh -eu -c \
  'pg_restore --username="$POSTGRES_USER" --dbname="$POSTGRES_DB" --clean --if-exists --exit-on-error --single-transaction --no-owner --no-privileges' \
  < "$archive"
compose run --rm migrate
compose up -d --wait --wait-timeout 180 api web
