#!/bin/sh
set -eu

repo_root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
deploy_script="$repo_root/deploy/production/deploy.sh"
backup_script="$repo_root/deploy/production/backup.sh"
test_root=$(mktemp -d "${TMPDIR:-/tmp}/play-pair-deploy-test.XXXXXX")
fake_bin="$test_root/bin"
env_file="$test_root/.env.production"
release_file="$test_root/.env.release"
docker_log="$test_root/docker.log"
curl_log="$test_root/curl.log"
frontend_dir="$test_root/frontend"

cleanup() {
  rm -rf "$test_root"
}
trap cleanup EXIT
trap 'exit 130' HUP INT TERM

mkdir -p "$fake_bin" "$test_root/backups" "$frontend_dir"
printf 'FROM scratch\n' > "$frontend_dir/Dockerfile"
git -C "$frontend_dir" init -q
git -C "$frontend_dir" config user.email "test@example.com"
git -C "$frontend_dir" config user.name "Test"
git -C "$frontend_dir" add Dockerfile
git -C "$frontend_dir" commit -q -m "init"

cat > "$fake_bin/docker" <<'EOF'
#!/bin/sh
printf '%s\n' "$*" >> "$FAKE_DOCKER_LOG"
printf 'docker-env API_IMAGE=%s WEB_IMAGE=%s\n' \
  "${API_IMAGE-<unset>}" "${WEB_IMAGE-<unset>}" >> "$FAKE_DOCKER_LOG"

prev=
env_count=0
for arg in "$@"; do
  if [ "$prev" = "--env-file" ]; then
    env_count=$((env_count + 1))
    if [ "$env_count" -eq 2 ] && [ -r "$arg" ]; then
      release_line=$(tr '\n' ' ' < "$arg")
      printf 'docker-release %s\n' "$release_line" >> "$FAKE_DOCKER_LOG"
    fi
  fi
  prev=$arg
done

case "$*" in
  *" ps --status running --services"*)
    printf '%s\n' db
    exit 0
    ;;
  *" exec -T db "*)
    printf '%s\n' test-backup
    exit 0
    ;;
  *" up -d "*)
    if [ "${FAKE_DOCKER_FAIL_FIRST_UP:-}" = 1 ] &&
      [ ! -f "$FAKE_DOCKER_UP_MARKER" ]; then
      : > "$FAKE_DOCKER_UP_MARKER"
      exit 1
    fi
    ;;
esac

exit 0
EOF

cat > "$fake_bin/curl" <<'EOF'
#!/bin/sh
url=
for argument in "$@"; do
  url=$argument
done
printf '%s\n' "$url" >> "$FAKE_CURL_LOG"
if [ -n "${FAKE_CURL_FAIL_ENDPOINT:-}" ] && [ "$url" = "$FAKE_CURL_FAIL_ENDPOINT" ]; then
  exit 22
fi
exit 0
EOF

cat > "$fake_bin/flock" <<'EOF'
#!/bin/sh
exit 0
EOF

chmod +x "$fake_bin/docker" "$fake_bin/curl" "$fake_bin/flock" "$deploy_script" "$backup_script"

old_api="play-pair-api:git-0000001"
old_web="play-pair-web:git-0000002"

cat > "$env_file" <<'EOF'
POSTGRES_DB=play-pair
POSTGRES_USER=play-pair
POSTGRES_PASSWORD=test-password
DEEPSEEK_API_KEY=test-key
PUBLIC_PORT=8081
EOF

reset_release() {
  {
    printf 'API_IMAGE=%s\n' "$old_api"
    printf 'WEB_IMAGE=%s\n' "$old_web"
  } > "$release_file"
}

run_deploy() {
  env \
    API_IMAGE="${TEST_API_IMAGE-}" \
    WEB_IMAGE="${TEST_WEB_IMAGE-}" \
    PATH="$fake_bin:$PATH" \
    PRODUCTION_ENV_FILE="$env_file" \
    PRODUCTION_RELEASE_FILE="$release_file" \
    BACKUP_DIR="$test_root/backups" \
    DEPLOY_LOCK_FILE="$test_root/deploy.lock" \
    FAKE_DOCKER_LOG="$docker_log" \
    FAKE_CURL_LOG="$curl_log" \
    FAKE_DOCKER_FAIL_FIRST_UP="${FAKE_DOCKER_FAIL_FIRST_UP:-}" \
    FAKE_DOCKER_UP_MARKER="$test_root/up.marker" \
    FAKE_CURL_FAIL_ENDPOINT="${FAKE_CURL_FAIL_ENDPOINT:-}" \
    sh "$deploy_script" "$@"
}

# 1. Normal build & deploy
reset_release
: > "$docker_log"
: > "$curl_log"
run_deploy --frontend-dir "$frontend_dir"
grep -F "build api web" "$docker_log" >/dev/null
grep -F "up -d --no-build --remove-orphans --wait" "$docker_log" >/dev/null
if grep -F " pull " "$docker_log" >/dev/null; then
  echo "not ok 1 - unexpectedly called docker compose pull" >&2
  exit 1
fi
grep -F "exec -T db" "$docker_log" >/dev/null
grep -Fx "http://127.0.0.1:8081/healthz" "$curl_log" >/dev/null
grep -Fx "http://127.0.0.1:8081/api/health" "$curl_log" >/dev/null
grep -Fx "http://127.0.0.1:8081/api/ready" "$curl_log" >/dev/null
grep -E '^API_IMAGE=play-pair-api:(git-|local)' "$release_file" >/dev/null
grep -E '^WEB_IMAGE=play-pair-web:git-' "$release_file" >/dev/null
echo "ok 1 - builds local images, probes health endpoints, runs backup, and writes .env.release"

# 2. Missing frontend directory / missing Dockerfile fails before calling docker
reset_release
: > "$docker_log"
if run_deploy --frontend-dir "$test_root/missing-frontend" 2>/dev/null; then
  echo "not ok 2a - succeeded with missing frontend directory" >&2
  exit 1
fi
test ! -s "$docker_log"
grep -F "API_IMAGE=$old_api" "$release_file" >/dev/null

no_dockerfile_dir="$test_root/no-dockerfile"
mkdir -p "$no_dockerfile_dir"
if run_deploy --frontend-dir "$no_dockerfile_dir" 2>/dev/null; then
  echo "not ok 2b - succeeded with missing frontend Dockerfile" >&2
  exit 1
fi
test ! -s "$docker_log"
grep -F "API_IMAGE=$old_api" "$release_file" >/dev/null
echo "ok 2 - rejects missing frontend directory or Dockerfile before invoking docker"

# 3. Failed up -d rolls back with --no-build and preserves .env.release
reset_release
: > "$docker_log"
rm -f "$test_root/up.marker"
if FAKE_DOCKER_FAIL_FIRST_UP=1 run_deploy --frontend-dir "$frontend_dir" 2>/dev/null; then
  echo "not ok 3 - reported a failed service start as successful" >&2
  exit 1
fi
grep -F "API_IMAGE=$old_api" "$release_file" >/dev/null
grep -F "WEB_IMAGE=$old_web" "$release_file" >/dev/null
grep -F -- "--env-file $release_file -f $repo_root/deploy/production/compose.yaml up -d --no-build --remove-orphans --wait" "$docker_log" >/dev/null
echo "ok 3 - rolls back with --no-build and keeps .env.release when up -d fails"

# 4. Failed /api/ready probe rolls back with --no-build and preserves .env.release
reset_release
: > "$docker_log"
if FAKE_CURL_FAIL_ENDPOINT=http://127.0.0.1:8081/api/ready \
  run_deploy --frontend-dir "$frontend_dir" 2>/dev/null; then
  echo "not ok 4 - reported a failed readiness probe as successful" >&2
  exit 1
fi
grep -F "API_IMAGE=$old_api" "$release_file" >/dev/null
grep -F "WEB_IMAGE=$old_web" "$release_file" >/dev/null
grep -F -- "--env-file $release_file -f $repo_root/deploy/production/compose.yaml up -d --no-build --remove-orphans --wait" "$docker_log" >/dev/null
echo "ok 4 - rolls back with --no-build and keeps .env.release when /api/ready fails"

# 5. First-time deploy and backup.sh without existing .env.release
unset FAKE_CURL_FAIL_ENDPOINT FAKE_DOCKER_FAIL_FIRST_UP
rm -f "$release_file"
: > "$docker_log"
backup_out=$(
  PATH="$fake_bin:$PATH" \
    PRODUCTION_ENV_FILE="$env_file" \
    PRODUCTION_RELEASE_FILE="$release_file" \
    BACKUP_DIR="$test_root/backups" \
    FAKE_DOCKER_LOG="$docker_log" \
    sh "$backup_script"
)
test -s "$backup_out"
: > "$docker_log"
run_deploy --frontend-dir "$frontend_dir"
test -f "$release_file"
grep -F "exec -T db" "$docker_log" >/dev/null
grep -E '^API_IMAGE=play-pair-api:' "$release_file" >/dev/null
grep -E '^WEB_IMAGE=play-pair-web:' "$release_file" >/dev/null
echo "ok 5 - supports first-time deploy and backup.sh without existing .env.release"

# 6. Redeploy on same commit generates a distinct tag without overwriting active rollback tag
first_api=$(awk -F= '/^API_IMAGE=/{print $2}' "$release_file")
first_web=$(awk -F= '/^WEB_IMAGE=/{print $2}' "$release_file")
: > "$docker_log"
rm -f "$test_root/up.marker"
if FAKE_DOCKER_FAIL_FIRST_UP=1 run_deploy --frontend-dir "$frontend_dir" 2>/dev/null; then
  echo "not ok 6 - expected simulated up failure" >&2
  exit 1
fi
built_release=$(grep '^docker-release ' "$docker_log" | head -n 1)
case "$built_release" in
  *"API_IMAGE=$first_api "*|*"WEB_IMAGE=$first_web "*)
    echo "not ok 6 - candidate tag reused active rollback tag: $built_release" >&2
    exit 1
    ;;
esac
test "$(awk -F= '/^API_IMAGE=/{print $2}' "$release_file")" = "$first_api"
test "$(awk -F= '/^WEB_IMAGE=/{print $2}' "$release_file")" = "$first_web"
echo "ok 6 - redeploy on same commit uses a distinct tag and preserves active rollback image"

# 7. Ambient API_IMAGE/WEB_IMAGE env vars do not leak into Compose
reset_release
: > "$docker_log"
TEST_API_IMAGE=stale-api TEST_WEB_IMAGE=stale-web \
  run_deploy --frontend-dir "$frontend_dir"
grep -Fx "docker-env API_IMAGE=<unset> WEB_IMAGE=<unset>" "$docker_log" >/dev/null
echo "ok 7 - removes ambient image variables before invoking Compose"

# 8. --skip-build --no-backup deploys explicit tags without build or backup
reset_release
: > "$docker_log"
run_deploy --skip-build --no-backup \
  --api-image play-pair-api:manual \
  --web-image play-pair-web:manual \
  --frontend-dir "$test_root/missing-frontend"
if grep -F "build api web" "$docker_log" >/dev/null; then
  echo "not ok 8 - unexpectedly built images with --skip-build" >&2
  exit 1
fi
if grep -F "exec -T db" "$docker_log" >/dev/null; then
  echo "not ok 8 - unexpectedly ran backup with --no-backup" >&2
  exit 1
fi
grep -F "API_IMAGE=play-pair-api:manual" "$release_file" >/dev/null
grep -F "WEB_IMAGE=play-pair-web:manual" "$release_file" >/dev/null
echo "ok 8 - supports --skip-build and --no-backup for manual image deployment"
