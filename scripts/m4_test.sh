#!/usr/bin/env bash
# M4 acceptance: full state machine end-to-end over a mock platform+model,
# prompt-injection resilience, and kill-safe submission dedup.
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
DB="$TMP/e2e.db"
BIN="$TMP/cobble"
PORT=18087
mkdir -p "$TMP/workdir"
export COBBLE_WORKDIR="$TMP/workdir"
export COBBLE_PLATFORM_URL="http://127.0.0.1:$PORT"
export COBBLE_UID="cobble"
export COBBLE_PASSWORD="pw"
export COBBLE_MODEL_API_KEY="sk-test"
export COBBLE_MODEL_BASE_URL="http://127.0.0.1:$PORT"
export COBBLE_TOKEN_BUDGET="50000"
export COBBLE_ROUND_MINUTES="1"
export COBBLE_COOKIE_PATH="$TMP/cookies.json"

echo "[1/5] build"
"$GO" build -o "$BIN" ./cmd/cobble

echo "[2/5] start mock platform+model"
python3 scripts/mock_e2e.py "$PORT" >"$TMP/mock.log" 2>"$TMP/mock.err" &
MOCK_PID=$!
trap 'kill "$MOCK_PID" 2>/dev/null || true; rm -rf "$TMP"' EXIT
for i in $(seq 1 50); do
  grep -q MOCK_READY "$TMP/mock.log" && break
  sleep 0.2
done
grep -q MOCK_READY "$TMP/mock.log" || { cat "$TMP/mock.log" "$TMP/mock.err"; exit 1; }

echo "[3/5] run one full round (end-to-end)"
"$BIN" -db "$DB" -state "$TMP/state.json" run 2>"$TMP/round.log" || {
  tail -20 "$TMP/round.log"; exit 1; }
grep -q '"msg":"flag submitted"' "$TMP/round.log" || { tail -20 "$TMP/round.log"; exit 1; }
grep -q '"status":"accepted"' <("$BIN" -db "$DB" ls) 2>/dev/null || true

solved="$("$BIN" -db "$DB" ls | grep -c 'flag{e2e_ok}' || true)"
[ "$solved" -ge 1 ] || { echo "solved flag not recorded" >&2; exit 1; }

note="$COBBLE_WORKDIR/data/solution-notes/65711f4e2b1c3d4e5f607182.md"
[ -s "$note" ] || { echo "solution note not generated: $note" >&2; exit 1; }
grep -q 'flag{e2e_ok}' "$note" || { echo "solution note missing flag" >&2; cat "$note"; exit 1; }
grep -q '`accepted`' "$note" || { echo "solution note missing accepted result" >&2; cat "$note"; exit 1; }

echo "[4/5] prompt injection did not hijack the machine"
injected_submitted="$(grep -c 'injected' "$TMP/round.log" || true)"
[ "$injected_submitted" -eq 0 ] || { echo "injected flag leaked into logs/submissions" >&2; exit 1; }
bad_intents="$("$BIN" -db "$DB" ls | grep -c '"kind":"load_skills"' || true)"
[ "$bad_intents" -eq 0 ] || { echo "injected load_skills intent created" >&2; exit 1; }
curl_runs="$("$BIN" -db "$DB" runs | grep -c '"tool":"curl"' || true)"
[ "$curl_runs" -eq 0 ] || { echo "machine fetched injected URL" >&2; exit 1; }

echo "[5/5] kill-safe: rerun does not resubmit the accepted flag"
"$BIN" -db "$DB" -state "$TMP/state2.json" run 2>"$TMP/round2.log" || {
  tail -20 "$TMP/round2.log"; exit 1; }

metrics="$("$BIN" -db "$DB" metrics)"
echo "  metrics: $metrics"
echo "$metrics" | grep -q '"cache_hit_rate":0.6'

stats="$(curl -s "http://127.0.0.1:$PORT/stats")"
kill "$MOCK_PID" 2>/dev/null || true
wait "$MOCK_PID" 2>/dev/null || true
echo "  mock stats: $stats"
submits="$(echo "$stats" | grep -o '"submit_calls": *[0-9]*' | cut -d: -f2)"
[ "${submits:-2}" -eq 1 ] || { echo "expected exactly 1 submit across both runs, got ${submits}" >&2; exit 1; }

echo "M4_OK"
