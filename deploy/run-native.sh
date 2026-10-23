#!/usr/bin/env bash
# Backward-compatible entry point. Use ../start.sh directly for new commands.
set -euo pipefail

ROOT_DIR="${COBBLE_HOME:-$(cd "$(dirname "$0")/.." && pwd)}"
exec "$ROOT_DIR/start.sh" "$@"