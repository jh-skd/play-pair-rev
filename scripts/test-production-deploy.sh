#!/bin/sh
set -eu

repo_root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
deploy_script="$repo_root/deploy/production/deploy.sh"
test_root=$(mktemp -d "${TMPDIR:-/tmp}/play-pair-deploy-test.XXXXXX")
fake_bin="$test_root/bin"
env_file="$test_root/.env.production"
release_file="$test_root/.env.release"
docker_log="$test_root/docker.log"

cleanup() {
  rm -rf "$test_root"
}
trap cleanup EXIT
trap 'exit 130' HUP INT TERM

mkdir -p "$fake_bin" "$test_root/backups"

cat > "$fake_bin/docker" <<'EOF'
#!/bin/sh
printf '%s\n' "$*" >> "$FAKE_DOCKER_LOG"
printf 'docker-env API_IMAGE=%s WEB_IMAGE=%s\n' \
  "${API_IMAGE-<unset>}" "${WEB_IMAGE-<unset>}" >> "$FAKE_DOCKER_LOG"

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
for argument in "$@"; do
  url=$argument
done
case "${FAKE_CURL_FAIL_ENDPOINT:-}" in
  "" ) exit 0 ;;
  *"${url##*:}"*) exit 22 ;;
esac
if [ -n "${FAKE_CURL_FAIL_ENDPOINT:-}" ] && [ "${url##*:}" = "${FAKE_CURL_FAIL_ENDPOINT#*:}" ]; then
  exit 22
fi
exit 0
EOF

cat > "$fake_bin/flock" <<'EOF'
#!/bin/sh
exit 0
EOF

chmod +x "$fake_bin/docker" "$fake_bin/curl" "$fake_bin/flock"

old_api=ghcr.io/example/play-pair-api@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
old_web=ghcr.io/example/play-pair-web@sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb
new_api=ghcr.io/example/play-pair-api@sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc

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
    FAKE_DOCKER_FAIL_FIRST_UP="${FAKE_DOCKER_FAIL_FIRST_UP:-}" \
    FAKE_DOCKER_UP_MARKER="$test_root/up.marker" \
    FAKE_CURL_FAIL_ENDPOINT="${FAKE_CURL_FAIL_ENDPOINT:-}" \
    sh "$deploy_script" "$@"
}

reset_release
: > "$docker_log"
run_deploy --api-image "$new_api"
grep -F "API_IMAGE=$new_api" "$release_file" >/dev/null
grep -F "WEB_IMAGE=$old_web" "$release_file" >/dev/null
grep -F "pull api web" "$docker_log" >/dev/null
grep -F "up -d --remove-orphans --wait" "$docker_log" >/dev/null
echo "ok 1 - deploys one new digest while retaining the other"

reset_release
if run_deploy --api-image ghcr.io/example/play-pair-api:latest; then
  echo "not ok 2 - accepted a mutable image tag" >&2
  exit 1
fi
grep -F "API_IMAGE=$old_api" "$release_file" >/dev/null
echo "ok 2 - rejects mutable image tags before deployment"

reset_release
rm -f "$test_root/up.marker"
if FAKE_DOCKER_FAIL_FIRST_UP=1 run_deploy --api-image "$new_api"; then
  echo "not ok 3 - reported a failed service start as successful" >&2
  exit 1
fi
grep -F "API_IMAGE=$old_api" "$release_file" >/dev/null
echo "ok 3 - keeps the active release when service startup fails"

reset_release
if FAKE_CURL_FAIL_ENDPOINT=http://127.0.0.1:8081/api/ready \
  run_deploy --api-image "$new_api"; then
  echo "not ok 4 - reported a failed readiness probe as successful" >&2
  exit 1
fi
grep -F "API_IMAGE=$old_api" "$release_file" >/dev/null
echo "ok 4 - keeps the active release when a readiness probe fails"

unset FAKE_CURL_FAIL_ENDPOINT FAKE_DOCKER_FAIL_FIRST_UP
rm -f "$release_file"
run_deploy --api-image "$new_api" --web-image "$old_web"
grep -F "API_IMAGE=$new_api" "$release_file" >/dev/null
grep -F "WEB_IMAGE=$old_web" "$release_file" >/dev/null
echo "ok 5 - bootstraps a release when no release record exists"

reset_release
: > "$docker_log"
TEST_API_IMAGE=stale-api TEST_WEB_IMAGE=stale-web \
  run_deploy --api-image "$new_api" --web-image "$old_web"
grep -Fx "docker-env API_IMAGE=<unset> WEB_IMAGE=<unset>" "$docker_log" >/dev/null
echo "ok 6 - removes ambient image variables before invoking Compose"
