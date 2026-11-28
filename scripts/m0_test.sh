#!/usr/bin/env bash
# M0 acceptance test: skeleton, sealing, heartbeat, timeout requeue.
set -euo pipefail
cd "$(dirname "$0")/.."

GO="${GO:-}"
if [ -z "$GO" ]; then
  # Prefer the bundled offline toolchain (tools/env.sh isolates it correctly).
  if [ -x "$PWD/tools/bin/go" ]; then
    GO="$PWD/tools/bin/go"
  elif command -v go >/dev/null 2>&1; then
    GO=go
  else
    echo "go not found" >&2
    exit 1
  fi
fi
command -v python3 >/dev/null || { echo "python3 not found" >&2; exit 1; }

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
DB="$TMP/m0.db"
STATE="$TMP/state.json"
BIN="$TMP/cobble"

echo "[1/7] build"
"$GO" build -o "$BIN" ./cmd/cobble

echo "[2/7] heartbeat file appears and tracks idle"
"$BIN" -db "$DB" -state "$STATE" -poll 200ms &
PID=$!
sleep 1
kill -TERM "$PID"
wait "$PID" || true
grep -q '"phase": *"idle"' "$STATE"
grep -q '"pid"' "$STATE"

echo "[3/7] boom intent is killed on timeout and requeued"
"$BIN" -db "$DB" -state "$STATE" add boom '{}'
"$BIN" -db "$DB" -state "$STATE" -once -worker-timeout 2s
"$BIN" -db "$DB" ls | grep -q '"status":"pending"'
"$BIN" -db "$DB" ls | grep -q '"attempts":1'

echo "[4/7] boom fails permanently after max attempts"
"$BIN" -db "$DB" -state "$STATE" -once -worker-timeout 1s
"$BIN" -db "$DB" -state "$STATE" -once -worker-timeout 1s
"$BIN" -db "$DB" ls | grep -q '"status":"failed"'
"$BIN" -db "$DB" ls | grep -q '"attempts":3'

echo "[5/7] echo intent completes"
"$BIN" -db "$DB" -state "$STATE" add echo '{"hello":"m0"}' >/dev/null
"$BIN" -db "$DB" -state "$STATE" -once
"$BIN" -db "$DB" ls | grep -q '"status":"done"'
"$BIN" -db "$DB" ls | grep -q 'hello'

echo "[6/7] memory seal trips instead of eating RAM"
"$BIN" -db "$DB" -state "$STATE" add oom '{}' >/dev/null
"$BIN" -db "$DB" -state "$STATE" -once -mem-limit 128
"$BIN" -db "$DB" ls | grep -q '"status":"done"'
"$BIN" -db "$DB" ls | grep -q 'sealed..: *true'

echo "[7/7] idle control plane RSS stays small"
"$BIN" -db "$DB" -state "$STATE" -poll 200ms &
PID=$!
sleep 2
RSS_KB="$(ps -o rss= -p "$PID" | tr -d ' ')"
kill -TERM "$PID"
wait "$PID" || true
[ "$RSS_KB" -lt 51200 ] || { echo "idle RSS too high: ${RSS_KB}KB" >&2; exit 1; }
echo "idle RSS: ${RSS_KB}KB"

echo "M0_OK"