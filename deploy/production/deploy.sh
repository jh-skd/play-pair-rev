#!/bin/sh
set -eu
umask 077

deploy_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
repo_root=$(CDPATH= cd -- "$deploy_dir/../.." && pwd)
env_file=${PRODUCTION_ENV_FILE:-"$repo_root/.env.production"}
release_file=${PRODUCTION_RELEASE_FILE:-"$repo_root/.env.release"}
compose_file="$deploy_dir/compose.yaml"
backup_dir=${BACKUP_DIR:-"$HOME/play-pair-backups"}
wait_timeout=${DEPLOY_WAIT_TIMEOUT:-180}
frontend_dir=${FRONTEND_DIR:-"$repo_root/../play-pair-rev-frontend"}
api_image=
web_image=
skip_build=0
no_backup=0
candidate_file=
deploy_started=0

fail() {
  echo "deploy: $*" >&2
  exit 1
}

cleanup() {
  [ -z "$candidate_file" ] || rm -f "$candidate_file"
}
trap cleanup EXIT

interrupted() {
  trap - HUP INT TERM
  cleanup
  if [ "$deploy_started" = 1 ]; then
    rollback || echo "deploy: rollback failed; manual intervention is required" >&2
  fi
  exit 130
}
trap interrupted HUP INT TERM

usage() {
  cat <<'EOF'
usage: deploy.sh [options]

Build and deploy the production stack from local backend and frontend sources.

Options:
  --frontend-dir PATH   Frontend repository path (default: $FRONTEND_DIR or ../play-pair-rev-frontend)
  --api-image IMAGE     Override target API image tag
  --web-image IMAGE     Override target web image tag
  --skip-build          Skip docker compose build and deploy specified or pinned images
  --no-backup           Skip pre-deploy pg_dump backup
  -h, --help            Show this help message
EOF
}

while [ "$#" -gt 0 ]; do
  case "$1" in
    --frontend-dir)
      [ "$#" -ge 2 ] && [ -n "$2" ] || fail "--frontend-dir requires a value"
      frontend_dir=$2
      shift 2
      ;;
    --api-image)
      [ "$#" -ge 2 ] && [ -n "$2" ] || fail "--api-image requires a value"
      api_image=$2
      shift 2
      ;;
    --web-image)
      [ "$#" -ge 2 ] && [ -n "$2" ] || fail "--web-image requires a value"
      web_image=$2
      shift 2
      ;;
    --skip-build)
      skip_build=1
      shift
      ;;
    --no-backup)
      no_backup=1
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      usage >&2
      fail "unknown argument: $1"
      ;;
  esac
done

test -r "$env_file" || fail "production env file is not readable: $env_file"
test -f "$compose_file" || fail "compose file not found: $compose_file"
command -v docker >/dev/null 2>&1 || fail "docker is required"
command -v curl >/dev/null 2>&1 || fail "curl is required"
command -v flock >/dev/null 2>&1 || fail "flock is required"

lock_file=${DEPLOY_LOCK_FILE:-"${TMPDIR:-/tmp}/play-pair-production-deploy.lock"}
exec 9>"$lock_file"
flock -n 9 || fail "another production deployment is already running"

if [ "$skip_build" = 0 ]; then
  test -d "$frontend_dir" || fail "frontend directory not found: $frontend_dir"
  frontend_dir=$(CDPATH= cd -- "$frontend_dir" && pwd)
  test -f "$frontend_dir/Dockerfile" || fail "frontend Dockerfile not found: $frontend_dir/Dockerfile"
  test -f "$repo_root/Dockerfile" || fail "backend Dockerfile not found: $repo_root/Dockerfile"
  export FRONTEND_DIR="$frontend_dir"
fi

read_env_value() {
  file=$1
  key=$2
  awk -v key="$key" '
    index($0, key "=") == 1 {
      print substr($0, length(key) + 2)
      found = 1
      exit
    }
    END { if (!found) exit 1 }
  ' "$file"
}

read_release_value() {
  [ -f "$release_file" ] || return 1
  read_env_value "$release_file" "$1"
}

validate_image() {
  image=$1
  label=$2
  case "$image" in
    ''|*[[:space:]]*)
      fail "$label must be a non-empty image reference without whitespace"
      ;;
  esac
}

resolve_repo_tag() {
  target_dir=$1
  prefix=$2
  current_image=$3
  if sha=$(git -C "$target_dir" rev-parse --short HEAD 2>/dev/null) && [ -n "$sha" ]; then
    tag="${prefix}:git-${sha}"
    if [ -n "$(git -C "$target_dir" status --porcelain 2>/dev/null || true)" ]; then
      tag="${tag}-dirty"
    fi
  else
    tag="${prefix}:local"
  fi
  # Never overwrite the currently active rollback tag when redeploying the same commit.
  if [ "$tag" = "$current_image" ]; then
    tag="${tag}-$(date -u +%Y%m%dT%H%M%SZ)"
  fi
  printf '%s\n' "$tag"
}

compose_base() {
  unset API_IMAGE WEB_IMAGE
  docker compose \
    --env-file "$env_file" \
    -f "$compose_file" \
    "$@"
}

compose_for_release() {
  selected_release=$1
  shift
  # Selected release files must outrank ambient image variables.
  unset API_IMAGE WEB_IMAGE
  docker compose \
    --env-file "$env_file" \
    --env-file "$selected_release" \
    -f "$compose_file" \
    "$@"
}

current_api=$(read_release_value API_IMAGE || true)
current_web=$(read_release_value WEB_IMAGE || true)

if [ "$skip_build" = 0 ]; then
  [ -n "$api_image" ] || api_image=$(resolve_repo_tag "$repo_root" play-pair-api "$current_api")
  [ -n "$web_image" ] || web_image=$(resolve_repo_tag "$frontend_dir" play-pair-web "$current_web")
else
  [ -n "$api_image" ] || api_image=$current_api
  [ -n "$web_image" ] || web_image=$current_web
  [ -n "$api_image" ] || fail "API_IMAGE is missing; pass --api-image or create .env.release"
  [ -n "$web_image" ] || fail "WEB_IMAGE is missing; pass --web-image or create .env.release"
fi

validate_image "$api_image" API_IMAGE
validate_image "$web_image" WEB_IMAGE

probe_host=${DEPLOY_PROBE_HOST:-127.0.0.1}
public_port=$(read_env_value "$env_file" PUBLIC_PORT || true)
public_port=${public_port:-8081}
case "$public_port" in
  ''|*[!0-9]*) fail "PUBLIC_PORT must be numeric" ;;
esac

release_parent=$(dirname -- "$release_file")
test -d "$release_parent" || fail "release directory does not exist: $release_parent"
candidate_file=$(mktemp "$release_file.tmp.XXXXXX")
{
  printf 'API_IMAGE=%s\n' "$api_image"
  printf 'WEB_IMAGE=%s\n' "$web_image"
} > "$candidate_file"
chmod 600 "$candidate_file"

compose_for_release "$candidate_file" config --quiet ||
  fail "compose configuration is invalid"

if [ "$no_backup" = 0 ] &&
  compose_base ps --status running --services 2>/dev/null | grep -qx db; then
  PRODUCTION_ENV_FILE="$env_file" \
    PRODUCTION_RELEASE_FILE="$release_file" \
    BACKUP_DIR="$backup_dir" \
    "$deploy_dir/backup.sh"
fi

if [ "$skip_build" = 0 ]; then
  compose_for_release "$candidate_file" build api web ||
    fail "failed to build the candidate images"
fi

rollback() {
  [ -f "$release_file" ] || return 0
  echo "deploy: restoring the previous image pair" >&2
  compose_for_release "$release_file" up -d --no-build --remove-orphans --wait \
    --wait-timeout "$wait_timeout"
}

deploy_started=1
if ! compose_for_release "$candidate_file" up -d --no-build --remove-orphans --wait \
  --wait-timeout "$wait_timeout"; then
  rollback || echo "deploy: rollback failed; manual intervention is required" >&2
  fail "production services did not become healthy"
fi

for endpoint in /healthz /api/health /api/ready; do
  if ! curl --fail --silent --show-error --max-time 10 \
    "http://${probe_host}:${public_port}${endpoint}" > /dev/null; then
    rollback || echo "deploy: rollback failed; manual intervention is required" >&2
    fail "health probe failed: $endpoint"
  fi
done

if ! mv "$candidate_file" "$release_file"; then
  rollback || echo "deploy: rollback failed; manual intervention is required" >&2
  fail "failed to install the new release record"
fi
candidate_file=
deploy_started=0
printf 'deployed API_IMAGE=%s\n' "$api_image"
printf 'deployed WEB_IMAGE=%s\n' "$web_image"
