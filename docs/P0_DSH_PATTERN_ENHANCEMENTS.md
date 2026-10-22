# Cobble P0: DSH-inspired harness enhancements

Date: 2026-10-22
Status: implemented

## Scope

This change keeps Cobble's Go control plane, SQLite state, Python one-shot worker,
resource seals, platform adapter, and flag grounding. It does not introduce DSH,
Node, pi-ai, MCP, ACP, subagents, or a new agent runtime.

## Added capabilities

### Append-only session log

- New `internal/harness.SessionLog`.
- Round events are written to `data/sessions/<session_id>/events.jsonl`.
- Events include monotonic sequence, hash-chain fields, safe metadata, prompt hashes,
  model responses, applied intents, tool results, evidence reads, schema reads, and
  progress warnings.
- Existing model-call JSONL audit remains in place.

### Evidence store and exact reads

- SQLite schema v4 adds:
  - `artifacts`
  - `artifact_chunks`
  - `model_calls`
  - `tool_metrics`
- Worker stdout/stderr files are indexed as immutable artifacts after tool execution.
- New action kind: `read_evidence`.
- `read_evidence` reads exact raw evidence slices without launching a worker.
- Chunk tags include flag, credential, URL, path, base64, hex, archive, pcap, and error.

### Prompt/context planner

- Tool catalog in the system prompt is now a compact name/category/tag list.
- New action kind: `tool_schema`, for on-demand exact schemas.
- Reason/recovery prompt includes evidence handles and progress warnings.
- Fact folding now uses token estimates and preserves high-value facts first.
- Model call metrics record prompt hash, usage, duration, phase, and status.

### Progress controller

- Action signatures suppress exact duplicate plans.
- Per-challenge no-yield streak is tracked.
- Tool metrics record new facts/artifacts and whether an action yielded evidence.
- Prompt context includes duplicate and stagnation warnings.

## New action protocol

```json
{"kind":"run_tool","payload":{"tool":"python_script","params":{"code":"print(1)"}}}
```

```json
{"kind":"read_evidence","payload":{"artifact_id":"intent-3-python_script-stdout","query":"flag|token|password","limit":20}}
```

```json
{"kind":"tool_schema","payload":{"tool":"tshark"}}
```

## Verification

- `go test ./...`
- `go vet ./...`
- `python3 -m compileall -q worker`
- `bash scripts/m4_test.sh`
- `bash scripts/m5_test.sh`
