#!/bin/sh
set -eu

root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
tool="$root/.tools/bin/oapi-codegen"

test -x "$tool" || {
  echo 'oapi-codegen is missing; run make tools' >&2
  exit 1
}

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT HUP INT TERM
mkdir -p "$tmp/internal/api/generated"
cp "$root/api/openapi.yaml" "$root/api/codegen.yaml" "$tmp/"

cd "$root"
go test ./internal/api -run '^TestOpenAPI' -count=1

(
  cd "$tmp"
  "$tool" --config codegen.yaml openapi.yaml
)
diff -u "$root/internal/api/generated/api.gen.go" "$tmp/internal/api/generated/api.gen.go"
