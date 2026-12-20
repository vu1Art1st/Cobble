#!/usr/bin/env bash
# Local one-shot CI gate for Cobble. Mirrors .github/workflows/ci.yml and adds
# the local build/start checks. Optional Playwright regression runs when
# COBBLE_CI_PLAYWRIGHT=1 and a Chromium binary (CHROME_PATH/chromium) exists.
set -euo pipefail

if [ -n "${ZSH_VERSION:-}" ]; then
  _cobble_self="${(%):-%x}"
elif [ -n "${BASH_VERSION:-}" ]; then
  _cobble_self="${BASH_SOURCE[0]}"
else
  _cobble_self="$0"
fi
ROOT_DIR="$(cd "$(dirname "$_cobble_self")/.." && pwd)"
unset _cobble_self
cd "$ROOT_DIR"

LOG_DIR="$ROOT_DIR/var/evidence/frontend"
mkdir -p "$LOG_DIR"
LOG_FILE="$LOG_DIR/ci-gate.log"
: > "$LOG_FILE"

run() {
  echo "==> $*" | tee -a "$LOG_FILE"
  "$@" 2>&1 | tee -a "$LOG_FILE"
}

echo "Cobble local CI gate $(date -u +%Y-%m-%dT%H:%M:%SZ)" | tee -a "$LOG_FILE"

run tools/bin/go vet ./...
run tools/bin/go test -count=1 ./...

run tools/bin/python -m compileall -q worker
run python3 -m pytest -q worker/tests

(
  cd control-plane
  run .venv/bin/python -m pytest -q
  run .venv/bin/python -m mypy
)

(
  cd frontend
  run node node_modules/typescript/bin/tsc -p tsconfig.json --noEmit
  run node node_modules/vitest/vitest.mjs run
  run node node_modules/vite/bin/vite.js build
)

run bash scripts/check_i18n.sh
run bash scripts/check_licenses.sh
run zsh scripts/check_licenses.sh

run bash ./start.sh build
run zsh ./start.sh build
run bash ./start.sh status
run zsh ./start.sh status
run bash tools/cobble-toolcheck
run zsh tools/cobble-toolcheck
run bash scripts/m0_test.sh

if [ "${COBBLE_CI_PLAYWRIGHT:-0}" = "1" ]; then
  if command -v "${CHROME_PATH:-chromium}" >/dev/null 2>&1; then
    run bash ./scripts/m0_test.sh
    # Phase-4 script performs real auth setup/login; it skips when auth is disabled.
    run env -u COBBLE_AUTH_DISABLED COBBLE_AGENT_ENABLE_FAKE=1 CHROME_PATH="${CHROME_PATH:-$(command -v chromium)}" node frontend/playwright-agent-phase4.mjs
  else
    echo "Playwright skipped: Chromium not found (set CHROME_PATH)" | tee -a "$LOG_FILE"
  fi
fi

echo "CI_GATE_OK" | tee -a "$LOG_FILE"
