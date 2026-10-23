#!/usr/bin/env bash
# Controlled rollout gate for the P0-P5 harness optimization.
#
# Usage:
#   scripts/harness_rollout.sh canary
#   scripts/harness_rollout.sh active
#   scripts/harness_rollout.sh rollback
set -euo pipefail
cd "$(dirname "$0")/.."

MODE="${1:-canary}"
case "$MODE" in
  canary)
    export COBBLE_HARNESS_CANONICAL=1
    export COBBLE_HARNESS_PARSE_RETRY=1
    export COBBLE_TOOL_PATH_INJECT=1
    ;;
  active)
    export COBBLE_HARNESS_CANONICAL=1
    export COBBLE_HARNESS_PARSE_RETRY=1
    export COBBLE_TOOL_PATH_INJECT=1
    ;;
  rollback)
    export COBBLE_HARNESS_CANONICAL=0
    export COBBLE_HARNESS_PARSE_RETRY=0
    export COBBLE_TOOL_PATH_INJECT=0
    ;;
  *)
    echo "usage: $0 canary|active|rollback" >&2
    exit 2
    ;;
esac

GO="${GO:-}"
if [ -z "$GO" ]; then
  if command -v go >/dev/null 2>&1; then GO=go
  elif [ -x "$HOME/.local/share/mise/installs/go/1.27.3/bin/go" ]; then
    GO="$HOME/.local/share/mise/installs/go/1.27.3/bin/go"
  else echo "go not found" >&2; exit 1; fi
fi

echo "harness rollout mode=$MODE canonical=$COBBLE_HARNESS_CANONICAL parse_retry=$COBBLE_HARNESS_PARSE_RETRY tool_path_inject=$COBBLE_TOOL_PATH_INJECT"
"$GO" test ./...
"$GO" vet ./...
tools/bin/python -m compileall -q worker scripts
bash scripts/m6_harness_test.sh
if [ "$MODE" != "rollback" ]; then
  bash scripts/m4_test.sh
fi
tools/bin/python scripts/harness_bench.py --db data/cobble.db --out "data/tests/harness-bench-${MODE}.jsonl"
echo "HARNESS_ROLLOUT_OK mode=$MODE"
