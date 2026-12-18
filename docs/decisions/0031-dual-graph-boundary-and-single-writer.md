# 0031: Dual-graph boundary and single writer

- Status: accepted
- Date: 2026-12-18
- Owners: Cobble core
- Supersedes: none
- Constrains: 0029

## Context

The Phase 5 preparation review found that Cobble has half of each graph the
workbench needs:

- `internal/blackboard` already stores `intents`, `facts`, `evidence_edges`,
  `artifacts`, `progress_state` and `memories`, but has no hints, no
  derivation lineage between facts/intents, no per-challenge resource graph and
  no read projection for the UI.
- The control plane also stores `task_intents` and exposes
  `GET /api/v1/tasks/{id}/intents` and `intents/{id}/resume`. That makes the
  intent fact already visible from two stores, not merely a future risk.

A graph that reads the BFF record would create a second source of truth for
intent and fact lineage and violate ADR-0029.

## Decision

1. **Challenge-scoped graphs.** One exploration graph exists per
   `workbench_challenges` row; Cases attach through the existing
   `workbench_case_scopes` relation. Cross-challenge edges are refused at write
   time.
2. **Node kinds are existing entities, not a new unified node table.**
   `goal` = `workbench_challenges`, `intent` = `intents`, `fact` = `facts`,
   `hint` = new `hints`, `finding` = `flag_candidates`. A read-only view
   (`v_graph_nodes`) projects them; there is no second node store.
3. **Exploration lineage is an edge table** (`graph_edges`) whose direction is
   always upstream → downstream. The allowed relations are `spawns`,
   `derived_from`, `yields`, `proves`, `supports`, `contradicts`, `depends_on`.
   Write validation in Go enforces the endpoint kind matrix, existence,
   same-challenge membership and no self-loops. Evidence edges
   (`evidence_edges`) are a different axis and are not merged into
   `graph_edges`.
4. **The resource graph is challenge-scoped** (`challenge_assets` with
   `UNIQUE(challenge_id, kind, identity_key)`), and identity is computed by
   program code. Anchors (`asset_anchors`) are the only physical bridge between
   the two graphs.
5. **Single writer.** Only `internal/blackboard` in Go core writes graph facts,
   hints, assets and anchors. The control plane and frontend are read-only
   projections; the BFF `task_intents` table is not a graph source. The only
   external write is `POST /api/v1/workbench/hints`, which appends a hint row and
   creates no edges.
6. **Hints are operator input** and may be written at any challenge state,
   including after the challenge is solved. They enter the next planner turn's
   prompt; they do not interrupt the current turn.
7. **Schema migration v16** adds `hints`, `graph_edges`, `challenge_assets`,
   `asset_anchors` and the read-only `v_graph_nodes`. Historical rows are not
   backfilled with invented edges.

## Alternatives considered

- **Read the BFF `task_intents` table.** Rejected: it would make the control
  plane a second writer and split lineage from core.
- **Create one unified `graph_nodes` table populated by triggers.** Rejected:
  it duplicates existing facts and needs a second write path to stay coherent.
- **Reuse `evidence_edges` for derivation.** Rejected: evidence edges connect
  facts to artifacts/chunks; lineage connects goals,intents,facts,hints and
  findings. Merging them loses both meanings.
- **A global (cross-challenge) asset library.** Rejected for Phase 5: a CTF
  challenge's attachments and artifacts must stay scoped to the challenge and
  its evidence chain.

## Consequences

### Positive

- A single read model for the reasoning chain and the challenge resources.
- Hints give the operator a formal write channel without editing prompts or
  injecting fake facts.
- Every edge is validated at write time, so the graph cannot silently become a
  chat log.

### Negative

- Writers must go through new Go APIs; the BFF cannot add a direct write route.
- `SetMaxOpenConns(1)` serializes graph writes under SQLite, so graph writes
  must stay in short transactions.
- `task_intents` remains as execution history until a separate ADR decides
  whether the two intent stores merge.

### Security and privacy

- Graph reads filter by environment and challenge scope.
- Credential assets store only a reference or mask, never the secret value.
- The topology API is read-only except hint creation.

## Migration and compatibility

- v16 is additive; existing databases open unchanged and old challenges begin
  growing a graph from that point.
- BFF routes read core through the existing core call channel or CLI export;
  they never mutate graph tables.
- Rollback: drop the v16 objects and stop exposing the read projection; core
  entity tables are untouched.

## Verification

- Go unit tests for edge legality (kind matrix, cross-challenge, self-loop,
  missing endpoint), hint append, asset dedup and anchor uniqueness.
- Migration test for v16 on a v15 database with existing data.
- BFF contract tests: `GET /api/v1/workbench/graph` is read-only, and
  `POST /api/v1/workbench/hints` writes exactly one hint and no edge.
- A solver turn with a hint proves the hint appears in the next reason prompt.
