#!/usr/bin/env bash
# Phase 5 Chinese-UI gate: user-visible Chinese lives in the i18n catalog
# (src/i18n/zh.ts and its error-code table), never inline in components.
# Test files and fixtures are allowed to contain Chinese assertions/data.
set -eu

ROOT=$(cd "$(dirname "$0")/.." && pwd)
cd "$ROOT/frontend/src"

RG="$ROOT/tools/bin/rg"
if [ ! -x "$RG" ]; then
  RG=rg
fi

bad=0
while IFS= read -r file; do
  [ -n "$file" ] || continue
  case "$file" in
    ./i18n/zh.ts|./i18n/errors.ts) continue ;;
    *.test.ts|*.test.tsx|*fixtures*.ts|*fixtures*.tsx) continue ;;
  esac
  printf 'i18n gate: bare Chinese outside the catalog: %s\n' "$file" >&2
  bad=1
done <<EOF
$("$RG" -l --pcre2 '[\x{4e00}-\x{9fff}]' -g '*.ts' -g '*.tsx' . 2>/dev/null || true)
EOF

if [ "$bad" -ne 0 ]; then
  exit 1
fi
printf 'i18n gate: OK\n'
