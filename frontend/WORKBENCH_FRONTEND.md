# Workbench frontend realignment

The React entry point now opens a session-first workbench. The fixed navigation covers Overview, Conversations, Tasks, Challenges, Reports, Evidence, Tools, Models, MCP, Agents and Settings.

## Data boundary

All screens consume `src/lib/workbench-api.ts`. `docs/WORKBENCH_API_CONTRACT.md` does not exist at the baseline, so this adapter currently uses strictly typed fixtures from `src/lib/workbench-fixtures.ts`. The sidebar explicitly identifies demo data. Mock state is stored only in browser local storage to verify refresh recovery; it is not a Cobble backend and no real provider/tool calls are made.

When the contract lands, replace each adapter method with the documented resource API and remove the corresponding fixture. No page contains a direct `fetch` or accesses DSH/control-plane private timeline semantics.

## Backend contract items needed

- Dashboard aggregates for tokens, cache, tool success, activity and model/MCP health.
- Session/message restore, model/agent selection, attachment upload, stop/resume and approval decisions.
- Search/filter/pagination and task control.
- Challenge import, source sync, artifact listing and grounded candidate submission.
- Versioned Markdown reports, generation, export and checkpoint recovery.
- Evidence/artifact content and cross-resource links.
- Model/MCP/Agent CRUD, connection testing, discovery, health and audit. API keys must be write-only.
- Runtime/data/safety settings and audit history.

The import, attachment, evidence download and model/agent selection controls expose UI entry points but intentionally do not pretend to perform undocumented backend operations.
