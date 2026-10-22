#!/bin/sh
set -eu

root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)

fail() {
  echo "make dev: $*" >&2
  exit 1
}

cd "$root"
if [ -f .env ]; then
  set -a
  . ./.env
  set +a
fi

frontend=${FRONTEND_DIR:-"$root/../play-pair-rev-frontend"}
backend_url=${BACKEND_URL:-http://127.0.0.1:8080}
DATABASE_URL=${DATABASE_URL:-${TEST_DATABASE_URL:-}}
export DATABASE_URL
test -d "$frontend" || fail "frontend repository not found at $frontend; set FRONTEND_DIR"
test -x "$frontend/node_modules/.bin/vite" || fail 'frontend dependencies are missing; run pnpm install'

server_bin=$(mktemp "${TMPDIR:-/tmp}/play-pair-server.XXXXXX")
backend_pid=
frontend_pid=

stop_process() {
  stop_pid=$1
  [ -n "$stop_pid" ] || return 0
  if kill -0 "$stop_pid" 2>/dev/null; then
    kill -TERM "$stop_pid" 2>/dev/null || true
    (
      sleep 5
      kill -KILL "$stop_pid" 2>/dev/null || true
    ) &
    stop_watchdog=$!
    wait "$stop_pid" 2>/dev/null || true
    kill "$stop_watchdog" 2>/dev/null || true
    wait "$stop_watchdog" 2>/dev/null || true
  else
    wait "$stop_pid" 2>/dev/null || true
  fi
}

cleanup() {
  trap - EXIT
  stop_process "$backend_pid"
  stop_process "$frontend_pid"
  rm -f "$server_bin"
}

trap 'exit 130' HUP INT TERM
trap cleanup EXIT

go build -o "$server_bin" ./cmd/server
GIN_MODE=release "$server_bin" &
backend_pid=$!
( cd "$frontend" && exec env BACKEND_URL="$backend_url" ./node_modules/.bin/vite ) &
frontend_pid=$!

while kill -0 "$backend_pid" 2>/dev/null && kill -0 "$frontend_pid" 2>/dev/null; do
  sleep 0.1
done

if ! kill -0 "$backend_pid" 2>/dev/null; then
  if wait "$backend_pid"; then status=0; else status=$?; fi
  backend_pid=
  stop_process "$frontend_pid"
  frontend_pid=
  exit "$status"
fi

if wait "$frontend_pid"; then status=0; else status=$?; fi
frontend_pid=
stop_process "$backend_pid"
backend_pid=
exit "$status"
