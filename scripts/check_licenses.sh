#!/usr/bin/env bash
# Cobble license / provenance / brand-isolation gate (Phase 1).
# Bash and zsh compatible. Run from any directory: scripts/check_licenses.sh
set -eu

if [ -n "${ZSH_VERSION:-}" ]; then
  _cobble_self="${(%):-%x}"
elif [ -n "${BASH_VERSION:-}" ]; then
  _cobble_self="${BASH_SOURCE[0]}"
else
  _cobble_self="$0"
fi
ROOT="$(cd "$(dirname "$_cobble_self")/.." && pwd)"
unset _cobble_self
cd "$ROOT"

fail=0
need_file() {
  if [ ! -f "$1" ]; then
    echo "license gate: missing $1" >&2
    fail=1
  fi
}

need_file LICENSE
need_file NOTICE
need_file docs/licensing/provenance.md
need_file docs/licensing/norma.md
need_file docs/legal/BRAND_AND_ASSETS.md
need_file docs/legal/TERMS_OF_USE_DRAFT.md
need_file docs/legal/TERMS_OF_USE.md
need_file docs/THIRD_PARTY_NOTICES.md

if [ -f LICENSE ]; then
  if ! grep -q "GNU AFFERO GENERAL PUBLIC LICENSE" LICENSE || ! grep -q "Version 3, 19 November 2007" LICENSE; then
    echo "license gate: LICENSE is not the AGPL-3.0 text" >&2
    fail=1
  fi
fi

if [ -f NOTICE ]; then
  for needle in "norma v0.4.3" "AGPL" "prtseek" "5871f19"; do
    if ! grep -q "$needle" NOTICE; then
      echo "license gate: NOTICE missing provenance marker: $needle" >&2
      fail=1
    fi
  done
fi

if [ -f docs/licensing/provenance.md ]; then
  for needle in "5871f19acb6a7a29b98c03dc81fbfaefc58f517c" "prtseek-v2.1.0" "norma" "v0.4.3" "AGPL-3.0"; do
    if ! grep -q "$needle" docs/licensing/provenance.md; then
      echo "license gate: provenance.md missing: $needle" >&2
      fail=1
    fi
  done
fi

# Every vendored Go module must be enumerated in the third-party notices.
if [ -f vendor/modules.txt ] && [ -f docs/THIRD_PARTY_NOTICES.md ]; then
  while IFS= read -r _line; do
    case "$_line" in
      "# "*)
        _mod="$(printf '%s' "$_line" | awk '{print $2}')"
        if [ -n "$_mod" ] && ! grep -q "$_mod" docs/THIRD_PARTY_NOTICES.md; then
          echo "license gate: Go module not listed in THIRD_PARTY_NOTICES.md: $_mod" >&2
          fail=1
        fi
        ;;
    esac
  done < vendor/modules.txt
fi

# Every direct npm dependency must be listed too.
if [ -f frontend/package.json ] && [ -f docs/THIRD_PARTY_NOTICES.md ]; then
  _deps="$(python3 - <<'PY' 2>/dev/null || true
import json
d = json.load(open("frontend/package.json"))
for key in ("dependencies", "devDependencies"):
    for name in d.get(key, {}):
        print(name)
PY
)"
  if [ -z "$_deps" ]; then
    echo "license gate: could not read frontend/package.json dependencies" >&2
    fail=1
  else
    for _dep in $_deps; do
      if ! grep -q "$_dep" docs/THIRD_PARTY_NOTICES.md; then
        echo "license gate: npm dependency not listed in THIRD_PARTY_NOTICES.md: $_dep" >&2
        fail=1
      fi
    done
  fi
fi

# Brand isolation: no third-party brand strings in runtime/frontend source.
_rg="$ROOT/tools/bin/rg"
if [ -x "$_rg" ]; then
  _hits="$("$_rg" -n --pcre2 -g '!**/__pycache__/**' 'PRTS|Rhodes Island|Arknights|PERSONAL RESEARCH TERMINAL|TACTICAL // CTF|prtseek\.ico|prtseek-mark|prtsseek' cmd internal control-plane/src frontend/src 2>/dev/null || true)"
  if [ -n "$_hits" ]; then
    echo "license gate: forbidden third-party brand string in runtime/frontend source:" >&2
    printf '%s\n' "$_hits" | head -20 >&2
    fail=1
  fi
else
  _hits="$(grep -RInE 'PRTS|Rhodes Island|Arknights|PERSONAL RESEARCH TERMINAL|TACTICAL // CTF|prtseek\.ico|prtseek-mark|prtsseek' cmd internal control-plane/src frontend/src 2>/dev/null | grep -v '__pycache__' || true)"
  if [ -n "$_hits" ]; then
    echo "license gate: forbidden third-party brand string in runtime/frontend source:" >&2
    printf '%s\n' "$_hits" | head -20 >&2
    fail=1
  fi
fi

# Third-party reference screenshots/assets must never enter docs or frontend public.
_bad_assets="$(find docs frontend/public -type f \( -iname 'prtseek*' -o -iname 'prtsseek*' -o -iname 'hhb-*ranking*' -o -iname '*.ico' \) 2>/dev/null || true)"
if [ -n "$_bad_assets" ]; then
  echo "license gate: third-party/reference asset found in docs or frontend public:" >&2
  printf '%s\n' "$_bad_assets" >&2
  fail=1
fi

if [ "$fail" -ne 0 ]; then
  exit 1
fi
echo "license gate: OK"
