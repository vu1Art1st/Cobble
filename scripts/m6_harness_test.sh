#!/usr/bin/env bash
# M6 acceptance: canonical tool contracts, script tool paths, and structured
# tshark evidence. All execution stays inside the remote work directory.
set -euo pipefail
cd "$(dirname "$0")/.."

PY="${COBBLE_PYTHON:-tools/bin/python}"
[ -x "$PY" ] || PY=python3
command -v "$PY" >/dev/null 2>&1 || { echo "python not found" >&2; exit 1; }

echo "[1/3] python_script exposes bundled tool paths"
"$PY" - <<'PY' | "$PY" worker/main.py > /tmp/cobble-m6-helper.json
import json
code = "from cobble_runtime import tool_path\nprint(tool_path('tshark'))"
print(json.dumps({"jsonrpc":"2.0","id":1,"params":{"kind":"run_tool","payload":{"tool":"python_script","params":{"code":code}}}}))
PY
"$PY" - <<'PY'
import json
r=json.load(open('/tmp/cobble-m6-helper.json'))
res=r.get('result', {})
assert res.get('status') == 'ok', res
assert res.get('summary'), res
PY

echo "[2/3] canonical contract rejects raw args"
if [ "${COBBLE_HARNESS_CANONICAL:-1}" = "0" ]; then
  echo "  canonical contracts disabled; skipped"
else
"$PY" - <<'PY' | "$PY" worker/main.py > /tmp/cobble-m6-args.json
import json
print(json.dumps({"jsonrpc":"2.0","id":1,"params":{"kind":"run_tool","payload":{"tool":"tshark","params":{"args":["-r","x"]}}}}))
PY
"$PY" - <<'PY'
import json
r=json.load(open('/tmp/cobble-m6-args.json'))
assert 'does not accept raw args' in r.get('error', {}).get('message', ''), r
PY
fi

echo "[3/3] structured tshark fields produce evidence metadata"
# This check needs a Modbus-over-TCP capture. The original contest fixture lived
# at task/工业数据流量分析之风机转速分析/题目/02.pcapng; task/ was folded into var/
# in the 2026-11-28 runtime migration (see AGENTS.md), so resolve the capture
# from the runtime data root and skip the check when no candidate exists.
PCAP=""
for _c in "task/工业数据流量分析之风机转速分析/题目/02.pcapng" \
          var/data/*/ex/02.pcapng \
          var/data/*/题目/02.pcapng; do
  if [ -f "$_c" ]; then PCAP="$_c"; break; fi
done
if [ -n "$PCAP" ] && [ -f "$PCAP" ]; then
  PCAP="$PCAP" "$PY" - <<'PY' | "$PY" worker/main.py > /tmp/cobble-m6-tshark.json
import json, os
params = {
  "path": os.environ["PCAP"],
  "mode": "fields",
  "display_filter": "modbus.func_code == 6 && tcp.dstport == 502",
  "fields": ["frame.number", "modbus.regval_uint16", "tcp.payload"],
}
print(json.dumps({"jsonrpc":"2.0","id":1,"params":{"kind":"run_tool","payload":{"tool":"tshark","params":params}}}))
PY
  "$PY" - <<'PY'
import json
r=json.load(open('/tmp/cobble-m6-tshark.json'))
res=r.get('result', {})
assert res.get('status') == 'ok', r
assert res.get('row_count', 0) >= 1, res
assert any('3000' in ' '.join(row) for row in res.get('sample_rows', [])), res
PY
else
  echo "  pcap fixture not present; skipped"
fi

echo "M6_OK"
