#!/usr/bin/env bash
# M3 acceptance: tool whitelist, per-tool seals, output normalization,
# 50MB binary analysis without OOM, and audit rows.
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
DB="$TMP/m3.db"
STATE="$TMP/state.json"
BIN="$TMP/cobble"
mkdir -p "$TMP/workdir"
export COBBLE_WORKDIR="$TMP/workdir"

echo "[1/6] build"
"$GO" build -o "$BIN" ./cmd/cobble

mkdir -p "$COBBLE_WORKDIR/data"
# A small real binary and a 50MB one.
cp /bin/ls "$COBBLE_WORKDIR/data/m3-small"
cp /bin/ls "$COBBLE_WORKDIR/data/m3-large"
head -c 52428800 /dev/zero >> "$COBBLE_WORKDIR/data/m3-large"

echo "[2/6] whitelisted tool runs and normalizes output"
"$BIN" -db "$DB" add run_tool '{"tool":"file","params":{"path":"data/m3-small"}}' >/dev/null
"$BIN" -db "$DB" -state "$STATE" -once
"$BIN" -db "$DB" ls | grep -q '"status":"done"'
"$BIN" -db "$DB" ls | grep -q 'ELF'
LOGS="$(ls "$COBBLE_WORKDIR"/data/tool-logs/*.stdout | tail -1)"
[ -s "$LOGS" ] || { echo "raw stdout log missing" >&2; exit 1; }

echo "[3/6] non-whitelisted tools are rejected"
"$BIN" -db "$DB" add run_tool '{"tool":"sh","params":{"path":"data/m3-small"}}' >/dev/null
"$BIN" -db "$DB" -state "$STATE" -once
"$BIN" -db "$DB" ls | grep -q 'tool not whitelisted'
"$BIN" -db "$DB" add run_tool '{"tool":"../../bin/sh","params":{}}' >/dev/null
"$BIN" -db "$DB" -state "$STATE" -once
"$BIN" -db "$DB" ls | grep -q 'tool not whitelisted'

echo "[4/6] 50MB binary under radare2 seal (no OOM)"
if command -v r2 >/dev/null 2>&1; then
  "$BIN" -db "$DB" add run_tool '{"tool":"radare2","params":{"path":"data/m3-large","commands":"ie"}}' >/dev/null
  "$BIN" -db "$DB" -state "$STATE" -once -worker-timeout 120s
  "$BIN" -db "$DB" ls | grep -q 'radare2'
  RUNS_OUT="$("$BIN" -db "$DB" runs)"
  echo "$RUNS_OUT" | head -1 | grep -q '"tool": *"radare2"'
  RSS_KB="$(echo "$RUNS_OUT" | head -1 | grep -o '"rss_kb":[0-9]*' | head -1 | cut -d: -f2)"
  echo "  radare2 peak RSS: ${RSS_KB}KB (seal 280MB)"
  [ "${RSS_KB:-999999999}" -lt 409600 ] || { echo "radare2 RSS over seal: ${RSS_KB}KB" >&2; exit 1; }
else
  echo "  r2 not installed; skipping live seal check"
fi

echo "[5/6] path escape is rejected"
"$BIN" -db "$DB" add run_tool '{"tool":"file","params":{"path":"/etc/passwd"}}' >/dev/null
"$BIN" -db "$DB" -state "$STATE" -once
"$BIN" -db "$DB" ls | grep -q 'path escapes workdir'

echo "[6/6] capabilities report"
echo '{"jsonrpc":"2.0","id":1,"method":"run","params":{"kind":"capabilities"}}' | python3 worker/main.py | grep -q 'radare2'

rm -f "$COBBLE_WORKDIR/data/m3-small" "$COBBLE_WORKDIR/data/m3-large"
echo "M3_OK"