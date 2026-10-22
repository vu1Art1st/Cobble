#!/usr/bin/env bash
# Native supervisor for Cobble: direct host execution + crash guard.
#
# Responsibilities:
#   1. run the cobble binary directly (no container);
#   2. restart it with exponential backoff if it crashes (kill -9, panic,
#      OOM, platform hiccup) — backoff resets after a healthy long run;
#   3. heartbeat watchdog: if state.json goes stale while the process is
#      alive, force-kill and restart (prevents zombie/hung agents);
#   4. build the binary on first start if it is missing.
#
# One `cobble run` = one round; the supervisor loops rounds forever.
set -uo pipefail

cd "${COBBLE_HOME:-$(cd "$(dirname "$0")/.." && pwd)}"

# Load the private runtime configuration by default. Shell exports still work.
COBBLE_ENV_FILE="${COBBLE_ENV_FILE:-$PWD/cobble.env}"
if [ -f "$COBBLE_ENV_FILE" ]; then
  set -a
  . "$COBBLE_ENV_FILE"
  set +a
fi

BIN="${COBBLE_BIN:-$PWD/bin/cobble}"
DB="${COBBLE_DB:-$PWD/data/cobble.db}"
STATE="${COBBLE_STATE:-$PWD/data/state.json}"
HEARTBEAT_TIMEOUT="${COBBLE_HEARTBEAT_TIMEOUT:-120}"
LOG="${COBBLE_LOG:-$PWD/data/cobble-supervisor.log}"

# Prefer the bundled portable Python (ships scapy/gmpy2) for the worker.
if [ -x "$PWD/tools/bin/python" ]; then
  export COBBLE_PYTHON="${COBBLE_PYTHON:-$PWD/tools/bin/python}"
fi

mkdir -p "$(dirname "$DB")" "$(dirname "$STATE")" "$(dirname "$LOG")"

log() { echo "[$(date '+%F %T')] $*" | tee -a "$LOG" >&2; }

child=0
shutdown() {
  log "supervisor stopping"
  if [ "$child" -ne 0 ]; then
    kill -TERM "$child" 2>/dev/null || true
    wait "$child" 2>/dev/null || true
  fi
  exit 0
}
trap shutdown TERM INT

go_bin() {
  if command -v go >/dev/null 2>&1; then command -v go
  elif [ -x "$HOME/.local/share/mise/installs/go/1.27.3/bin/go" ]; then
    echo "$HOME/.local/share/mise/installs/go/1.27.3/bin/go"
  else echo ""; fi
}

ensure_binary() {
  if [ -x "$BIN" ]; then return 0; fi
  local go
  go="$(go_bin)"
  if [ -z "$go" ]; then log "ERROR: no go toolchain to build $BIN"; return 1; fi
  log "building cobble binary"
  "$go" build -trimpath -ldflags="-s -w" -o "$BIN" ./cmd/cobble
}

backoff=1
while true; do
  if ! ensure_binary; then sleep 10; continue; fi

  started_at="$(date +%s)"
  log "starting cobble round (pid will follow)"
  "$BIN" -db "$DB" -state "$STATE" run &
  child=$!

  # Watchdog: poll liveness + heartbeat freshness.
  forced=0
  while kill -0 "$child" 2>/dev/null; do
    if [ -f "$STATE" ]; then
      age=$(( $(date +%s) - $(stat -c %Y "$STATE") ))
      if [ "$age" -gt "$HEARTBEAT_TIMEOUT" ]; then
        log "heartbeat stale ${age}s > ${HEARTBEAT_TIMEOUT}s; killing pid $child"
        kill -9 "$child" 2>/dev/null || true
        forced=1
        break
      fi
    fi
    sleep 5
  done

  wait "$child" 2>/dev/null
  rc=$?
  child=0
  ran=$(( $(date +%s) - started_at ))

  if [ "$forced" -eq 1 ]; then
    log "cobble force-restarted after heartbeat stall"
    rc=137
  else
    log "cobble exited rc=$rc after ${ran}s"
  fi

  # Healthy long run: reset backoff so the next round starts immediately.
  if [ "$ran" -ge 60 ]; then
    backoff=1
  else
    sleep "$backoff"
    backoff=$(( backoff * 2 ))
    [ "$backoff" -gt 60 ] && backoff=60
  fi
done