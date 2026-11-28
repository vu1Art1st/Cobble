#!/usr/bin/env bash
# Start the full Cobble workspace with no DSH or Pi dependency by default.
set -euo pipefail
# Portable self-location: works under bash and zsh, executed or sourced.
if [ -n "${ZSH_VERSION:-}" ]; then
  _cobble_self="${(%):-%x}"
elif [ -n "${BASH_VERSION:-}" ]; then
  _cobble_self="${BASH_SOURCE[0]}"
else
  _cobble_self="$0"
fi
ROOT_DIR="$(cd "$(dirname "$_cobble_self")/.." && pwd)"
unset _cobble_self
cd "$ROOT_DIR/control-plane"

export COBBLE_PROFILE=full
UV="${UV:-$(command -v uv || true)}"
[[ -n "$UV" ]] || { echo "uv is required to install the locked full profile" >&2; exit 1; }

SYNC_ARGS=(sync --locked --no-dev)
if [[ "${COBBLE_ENABLE_DSH:-0}" == "1" ]]; then
  SYNC_ARGS+=(--extra harness)
fi
"$UV" "${SYNC_ARGS[@]}"
exec "$UV" run --locked --no-dev cobble-api "$@"
