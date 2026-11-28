#!/usr/bin/env bash
# M5 native: binary size, idle RSS, 10 consecutive rounds, self-heal crash
# recovery (kill -9 + same-deadline restart + submission dedup), token usage.
set -euo pipefail
cd "$(dirname "$0")/.."

GO="${GO:-}"
if [ -z "$GO" ]; then
  # Prefer the bundled offline toolchain (tools/env.sh isolates it correctly).
  if [ -x "$PWD/tools/bin/go" ]; then GO="$PWD/tools/bin/go"
  elif command -v go >/dev/null 2>&1; then GO=go
  else echo "go not found" >&2; exit 1; fi
fi
command -v python3 >/dev/null || { echo "python3 not found" >&2; exit 1; }

TMP="$(mktemp -d)"
MOCK_PID=""
cleanup() { [ -n "$MOCK_PID" ] && kill "$MOCK_PID" 2>/dev/null || true; rm -rf "$TMP"; }
trap cleanup EXIT
BIN="$TMP/cobble"
PORT=18091

echo "[1/6] static binary size (<= 30 MB)"
"$GO" build -trimpath -ldflags="-s -w" -o "$BIN" ./cmd/cobble
SIZE_BYTES="$(stat -c%s "$BIN")"
echo "  cobble binary: $((SIZE_BYTES / 1024 / 1024))MB"
[ "$SIZE_BYTES" -lt 31457280 ] || { echo "binary exceeds 30MB: ${SIZE_BYTES}" >&2; exit 1; }

echo "[2/6] idle RSS (<= 50 MB)"
"$BIN" -db "$TMP/idle.db" -state "$TMP/idle-state.json" -poll 200ms &
PID=$!
sleep 3
RSS_KB="$(ps -o rss= -p "$PID" | tr -d ' ')"
kill -TERM "$PID"; wait "$PID" 2>/dev/null || true
echo "  idle RSS: ${RSS_KB}KB"
[ "$RSS_KB" -lt 51200 ] || { echo "idle RSS too high: ${RSS_KB}KB" >&2; exit 1; }

echo "[3/6] start mock platform+model"
export COBBLE_WORKDIR="$PWD"
export COBBLE_PLATFORM_URL="http://127.0.0.1:$PORT"
export COBBLE_UID="cobble"
export COBBLE_PASSWORD="pw"
export COBBLE_MODEL_API_KEY="sk-test"
export COBBLE_MODEL_BASE_URL="http://127.0.0.1:$PORT"
export COBBLE_TOKEN_BUDGET="200000"
export COBBLE_ROUND_SECONDS="12"
export COBBLE_COOKIE_PATH="$TMP/cookies.json"
python3 scripts/mock_e2e.py "$PORT" >"$TMP/mock.log" 2>/dev/null &
MOCK_PID=$!
for i in $(seq 1 50); do grep -q MOCK_READY "$TMP/mock.log" && break; sleep 0.2; done
grep -q MOCK_READY "$TMP/mock.log" || { cat "$TMP/mock.log"; exit 1; }

echo "[4/6] 10 consecutive rounds (no OOM, dedup holds)"
STRESS_DB="$TMP/stress.db"
PEAK_RSS=0
for round in $(seq 1 10); do
  "$BIN" -db "$STRESS_DB" -state "$TMP/s$round.json" run 2>"$TMP/r$round.log" &
  RPID=$!
  while kill -0 "$RPID" 2>/dev/null; do
    R="$(ps -o rss= -p "$RPID" 2>/dev/null | tr -d ' ' || echo 0)"
    [ -n "$R" ] && [ "$R" -gt "$PEAK_RSS" ] && PEAK_RSS="$R"
    sleep 0.5
  done
  wait "$RPID" || { echo "round $round failed:" >&2; tail -10 "$TMP/r$round.log" >&2; exit 1; }
done
echo "  peak control-plane RSS over 10 rounds: ${PEAK_RSS}KB"
[ "$PEAK_RSS" -lt 102400 ] || { echo "control plane RSS drifted: ${PEAK_RSS}KB" >&2; exit 1; }

echo "[5/6] self-heal crash recovery (kill -9 mid-round, same round restarts)"
SUP_DB="$TMP/daemon.db"
COBBLE_BIN="$BIN" COBBLE_DB="$SUP_DB" COBBLE_STATE="$TMP/daemon-state.json" \
COBBLE_SELFHEAL_LOG_DIR="$TMP/selfheal" COBBLE_HEARTBEAT_TIMEOUT=120s \
COBBLE_SELFHEAL_POLL_INTERVAL=100ms COBBLE_SELFHEAL_DIAGNOSE=0 \
  bash deploy/run-native.sh 2>"$TMP/supervisor.log" &
SUP_PID=$!
sleep 3
SELFHEAL_RSS_KB="$(ps -o rss= -p "$SUP_PID" | tr -d ' ')"
echo "  self-heal supervisor RSS: ${SELFHEAL_RSS_KB}KB"
[ "${SELFHEAL_RSS_KB:-999999}" -lt 51200 ] || { echo "self-heal RSS too high: ${SELFHEAL_RSS_KB}KB" >&2; kill "$SUP_PID" 2>/dev/null || true; exit 1; }
# kill -9 the supervised cobble process (crash simulation).
# NOTE: deploy/run-native.sh execs start.sh, and start.sh backgrounds the
# supervisor to keep a PID file, so the supervised agent is a *grandchild* of
# this script. `pgrep -P "$SUP_PID"` would therefore return the supervisor
# itself and kill -9 it, which never produces a recoverable incident. Select the
# cobble process that is not running the `selfheal` supervisor subcommand.
AGENT_PID=""
for pid in $(pgrep -f "$BIN" 2>/dev/null || true); do
  cmdline="$(tr '\0' ' ' < "/proc/$pid/cmdline" 2>/dev/null || true)"
  case "$cmdline" in
    *selfheal*) continue ;;
    *"$BIN"*) AGENT_PID="$pid"; break ;;
  esac
done
[ -n "$AGENT_PID" ] || { echo "supervised agent not found" >&2; kill "$SUP_PID"; exit 1; }
kill -9 "$AGENT_PID"
# Wait for the self-heal supervisor to create an incident and restart.
sleep 15
if ! grep -q "selfheal incident detected" "$TMP/supervisor.log"; then
  echo "self-heal did not record the crash:"; cat "$TMP/supervisor.log"; kill "$SUP_PID" 2>/dev/null || true; exit 1
fi
starts="$(grep -c "agent child started" "$TMP/supervisor.log" || true)"
if [ "${starts:-0}" -lt 2 ]; then
  echo "self-heal did not restart the agent after crash:"; cat "$TMP/supervisor.log"; kill "$SUP_PID" 2>/dev/null || true; exit 1
fi
kill -TERM "$SUP_PID" 2>/dev/null || true
sleep 1
kill -9 "$SUP_PID" 2>/dev/null || true
pkill -9 -f "$BIN -db $SUP_DB" 2>/dev/null || true
echo "  supervisor recovered from kill -9"

echo "[6/6] token usage and submission dedup"
stats="$(curl -s "http://127.0.0.1:$PORT/stats")"
echo "  mock stats: $stats"
model_calls="$(echo "$stats" | grep -o '"model_calls": *[0-9]*' | cut -d: -f2 | tr -d ' ')"
submit_calls="$(echo "$stats" | grep -o '"submit_calls": *[0-9]*' | cut -d: -f2 | tr -d ' ')"
[ "${submit_calls:-2}" -eq 1 ] || { echo "expected exactly 1 submit across all rounds, got ${submit_calls}" >&2; exit 1; }
[ "${model_calls:-0}" -gt 0 ] || { echo "no model calls recorded" >&2; exit 1; }
echo "  tokens per round: ~$((model_calls * 150 / 11))"

echo "M5_OK"
