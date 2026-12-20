#!/usr/bin/env bash
set -euo pipefail

fuzztime="${1:-${FUZZTIME:-3s}}"
if [[ ! "$fuzztime" =~ ^[1-9][0-9]*([smh]|ms|x)$ ]]; then
  echo "invalid fuzztime: ${fuzztime} (expected e.g. 3s, 30s, 1m, 1000x)" >&2
  exit 2
fi

count=0
while IFS= read -r pkg; do
  listed=$(go test -list '^Fuzz' "$pkg")
  while IFS= read -r target; do
    if [[ -z "$target" ]]; then
      continue
    fi
    echo "=== Fuzzing ${pkg} ${target} (${fuzztime}) ==="
    go test -run='^$' -fuzz="^${target}\$" -fuzztime="${fuzztime}" "$pkg"
    count=$((count + 1))
  done < <(printf '%s\n' "$listed" | grep '^Fuzz' || true)
done < <(go list ./...)

if [[ "$count" -eq 0 ]]; then
  echo "error: no Go fuzz targets discovered" >&2
  exit 1
fi

echo "Fuzzed ${count} target(s) (${fuzztime} each)"
