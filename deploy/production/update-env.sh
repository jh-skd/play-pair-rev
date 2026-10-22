#!/bin/sh
set -eu
umask 077

deploy_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
env_file=${PRODUCTION_ENV_FILE:-"$deploy_dir/../../.env.production"}
changes_file=
updated_file=

fail() {
  echo "update-env: $*" >&2
  exit 1
}

cleanup() {
  [ -z "$changes_file" ] || rm -f "$changes_file"
  [ -z "$updated_file" ] || rm -f "$updated_file"
}
trap cleanup EXIT
trap 'exit 130' HUP INT TERM

test "$#" -gt 0 || fail "usage: $0 KEY=value [KEY=value ...]"
test -f "$env_file" || fail "production env file not found: $env_file"

changes_file=$(mktemp)
updated_file=$(mktemp "${env_file}.tmp.XXXXXX")

for assignment in "$@"; do
  case "$assignment" in
    *=*) ;;
    *) fail "expected KEY=value: $assignment" ;;
  esac

  key=${assignment%%=*}
  value=${assignment#*=}
  case "$key" in
    RELEASE|POSTGRES_DB|POSTGRES_USER|FRONTEND_DIR|PUBLIC_BIND|PUBLIC_PORT|DOCKER_SUBNET|PLANNING_TIMEOUT|ADMIN_EMAIL|ADMIN_ACTOR) ;;
    POSTGRES_PASSWORD|DEEPSEEK_API_KEY) fail "$key is secret and cannot be changed by this command" ;;
    *) fail "unsupported key: $key" ;;
  esac
  case "$value" in
    *"	"*) fail "$key contains a tab" ;;
  esac

  occurrences=$(awk -v prefix="$key=" 'index($0, prefix) == 1 { count++ } END { print count + 0 }' "$env_file")
  [ "$occurrences" -le 1 ] || fail "$key occurs more than once"
  printf '%s\t%s\n' "$key" "$value" >> "$changes_file"
done

for secret in POSTGRES_PASSWORD DEEPSEEK_API_KEY; do
  occurrences=$(awk -v prefix="$secret=" 'index($0, prefix) == 1 { count++ } END { print count + 0 }' "$env_file")
  [ "$occurrences" -eq 1 ] || fail "$secret must occur exactly once"
done

secret_digest() {
  if command -v sha256sum >/dev/null 2>&1; then
    {
      sed -n 's/^POSTGRES_PASSWORD=//p' "$env_file"
      sed -n 's/^DEEPSEEK_API_KEY=//p' "$env_file"
    } | sha256sum | awk '{print $1}'
    return
  fi
  {
    sed -n 's/^POSTGRES_PASSWORD=//p' "$env_file"
    sed -n 's/^DEEPSEEK_API_KEY=//p' "$env_file"
  } | shasum -a 256 | awk '{print $1}'
}

digest_before=$(secret_digest)
awk -F '\t' '
  NR == FNR {
    values[$1] = $2
    keys[++count] = $1
    next
  }
  {
    matched = 0
    for (i = 1; i <= count; i++) {
      if (index($0, keys[i] "=") == 1) {
        if (!seen[keys[i]]) {
          print keys[i] "=" values[keys[i]]
          seen[keys[i]] = 1
        }
        matched = 1
      }
    }
    if (!matched) print
  }
  END {
    for (i = 1; i <= count; i++) {
      if (!seen[keys[i]]) print keys[i] "=" values[keys[i]]
    }
  }
' "$changes_file" "$env_file" > "$updated_file"

chmod 600 "$updated_file"
digest_after=$(
  if command -v sha256sum >/dev/null 2>&1; then
    {
      sed -n 's/^POSTGRES_PASSWORD=//p' "$updated_file"
      sed -n 's/^DEEPSEEK_API_KEY=//p' "$updated_file"
    } | sha256sum | awk '{print $1}'
  else
    {
      sed -n 's/^POSTGRES_PASSWORD=//p' "$updated_file"
      sed -n 's/^DEEPSEEK_API_KEY=//p' "$updated_file"
    } | shasum -a 256 | awk '{print $1}'
  fi
)
[ "$digest_before" = "$digest_after" ] || fail "secret values changed unexpectedly"

mv "$updated_file" "$env_file"
updated_file=

awk -F '\t' '{ print "updated " $1 }' "$changes_file"
