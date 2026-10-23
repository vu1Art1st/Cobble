#!/usr/bin/env bash
# Native production entry: one fully managed round with self-heal enabled.
# After the debug phase, the operator or scheduler starts this script once.
set -euo pipefail

cd "${COBBLE_HOME:-$(cd "$(dirname "$0")/.." && pwd)}"

COBBLE_ENV_FILE="${COBBLE_ENV_FILE:-$PWD/cobble.env}"
if [ -f "$COBBLE_ENV_FILE" ]; then
  set -a
  . "$COBBLE_ENV_FILE"
  set +a
fi

BIN="${COBBLE_BIN:-$PWD/bin/cobble}"
DB="${COBBLE_DB:-$PWD/data/cobble.db}"
STATE="${COBBLE_STATE:-$PWD/data/state.json}"
export COBBLE_WORKDIR="${COBBLE_WORKDIR:-$PWD}"
export COBBLE_SELFHEAL_LOG_DIR="${COBBLE_SELFHEAL_LOG_DIR:-$PWD/data/selfheal}"

if [ -x "$PWD/tools/bin/python" ]; then
  export COBBLE_PYTHON="${COBBLE_PYTHON:-$PWD/tools/bin/python}"
fi

mkdir -p "$(dirname "$DB")" "$(dirname "$STATE")" "$COBBLE_SELFHEAL_LOG_DIR"

go_bin() {
  if [ -x "$PWD/tools/bin/go" ]; then
    echo "$PWD/tools/bin/go"
  elif command -v go >/dev/null 2>&1; then
    command -v go
  elif [ -x "$HOME/.local/share/mise/installs/go/1.27.3/bin/go" ]; then
    echo "$HOME/.local/share/mise/installs/go/1.27.3/bin/go"
  else
    echo ""
  fi
}

if [ ! -x "$BIN" ]; then
  GO="$(go_bin)"
  if [ -z "$GO" ]; then
    echo "no Go toolchain available to build $BIN" >&2
    exit 1
  fi
  "$GO" build -trimpath -ldflags="-s -w" -o "$BIN" ./cmd/cobble
fi

exec "$BIN" \
  -db "$DB" \
  -state "$STATE" \
  -worker "${COBBLE_WORKER:-worker/main.py}" \
  -tools "${COBBLE_TOOLS:-tools/manifest.json}" \
  -skills "${COBBLE_SKILLS:-skills/manifest.json}" \
  selfheal run
