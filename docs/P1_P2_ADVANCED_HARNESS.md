# Cobble P1/P2 advanced harness

Date: 2026-10-22
Status: implemented baseline

## P1

- Evidence Retrieval v2:
  - SQLite schema v5.
  - `artifact_chunks_fts` FTS5 index.
  - `read_evidence` supports `query`, `tag`, `artifact_id`, `offset`, `limit`,
    and `context_lines`.
- Context Compaction v2:
  - source-linked deterministic compaction for large fact histories.
  - compaction records are stored in `context_summaries`.
- Multi-step plan v2:
  - intents support `id` and `depends_on`.
  - plan array order is the execution order.
- Progress v2:
  - exact duplicate suppression.
  - near-duplicate pattern warnings.
  - no-yield streak guidance.
- Metrics:
  - `cobble metrics` prints model/tool/token/yield summary.
- Long-term memory baseline:
  - `remember` and `recall` action kinds.
  - `memories` and `memories_fts` SQLite tables.

## P2

- MCP stdio client:
  - package `internal/mcp`.
  - initialize, tools/list, tools/call.
  - CLI:
    - `COBBLE_MCP_COMMAND='...' cobble mcp-list`
    - `COBBLE_MCP_COMMAND='...' cobble mcp-call <tool> '<json>'`
- Bounded planner/worker/verifier protocol:
  - package `internal/agents`.
  - no free-form agent-to-agent messaging.
- DSH/pi-ai remain optional design references only; no runtime dependency was added.

## Verification

- `go test ./...`
- `go vet ./...`
- `python3 -m compileall -q worker`
- `bash scripts/m4_test.sh`
- `bash scripts/m5_test.sh`
