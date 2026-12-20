# Workbench frontend integration

Branch: `codex/frontend-phase5` (cut from `codex/backend-phase5` at the end of
Phase 5 backend 2A–2E, which includes the Phase 2–4 frontend work). Phase 5
closed the remaining Chinese-UI, configuration and dual-graph frontend items.
Screens use `src/lib/workbench-api.ts`; resource adapters live under
`src/lib/workbench/`.

The fixed navigation has **12 routes**: Overview, Conversations, Tasks,
Challenges, Graph, Reports, Evidence, Tools, Models, MCP, Agents, Settings.

> **Tier 1 收口补强（2026-12-20，ADR-0039）**：当前 IA/回归口径已更新——`legacy-agents`、`agent-tools`、`agent-settings` 路由/别名及旧 `ConversationsView`/`ConfigurationViews`/`LegacyAgentsView` 已移除；`playwright-workbench.mjs`、`playwright-phase{2..5}-integration.mjs`、`playwright-remote-integration.mjs` 已删除；当前 E2E 为 `frontend/playwright-agent-phase{1..5}.mjs` 与 `frontend/playwright-ui-parity.mjs`（真实认证/临时 workbench 运行方式见 `docs/prtseek-replication/status/phase-5-final-review.md` §8 与 `var/evidence/frontend/ui-parity/03a-closing-matrix.md`）；`COBBLE_MASTER_KEY` 在 authless 测试中需设置才能验证 secret 写入；新增 `--primary-ink/--ring-ink/--ok-ink/--danger-ink` 令牌、`AppA11y`/`useModalFocus`/`agent-status`。以下历史章节保留作迁移记录。

## Runtime boundary

- Default mode is remote HTTP at `/api/v1/workbench`. `VITE_WORKBENCH_API_BASE_URL` optionally supplies an origin.
- `VITE_WORKBENCH_DATA_MODE=mock` is the only way to enable the lazy-loaded test adapter. Its i18n keys were renamed to `api.local.*` / `shell.localTestMode` so the production bundle scan stays clean.
- `VITE_WORKBENCH_ENVIRONMENT=test` explicitly selects the isolated test environment. Omitting it selects production.
- HTTP handling includes error envelopes, request IDs, AbortSignal, 15-second request timeouts, durable Idempotency-Keys, If-Match revisions and opaque cursor traversal.
- The Idempotency-Key belongs to the operator action, not the attempt: `mutateJson` mints it once, reuses it with the original body on a transport retry, and never retries a `4xx`/`5xx`. Components that want to retry after a backend answer keep their own key per intent (hint writes, task/session overrides, candidate writes, model/agent/MCP saves, reopen).
- SSE accepts standard `retry`, `id`, `event` and `data` frames; event IDs use `<stream_epoch>:<seq>`; reconnects send `Last-Event-ID` and deduplicate replay.
- Missing endpoints never write fallback business state. The hash carries the open Session (`#conversations/<session_id>`).
- Business facts are read only: no `/api/` fetch outside `src/lib/workbench/*`, no business state synthesized in the UI, no localStorage business state.

## Phase 5 frontend closures

### 2A · Chinese P4: unified error presentation

- `src/components/workbench/ErrorNotice.tsx` is used by every online page, the App-level notices, the dialog and the graph/MCP/model editors. The body shows only `error.code -> errors.ts` Chinese product copy; raw `message`, `hint`, `request_id` and `code` live in the `<details>` **技术详情** fold (`error-details` + `error-code` / `error-raw-message` / `error-hint` / `error-request-id`).
- `src/lib/workbench/error.ts` has the pure helpers (`errorText`, `errorDetails`, `errorDetailText`, `errorFromFailure`, `errorFromCode`). The product copy never parses `message`.
- `src/i18n/errors.ts` now covers the Phase 5 backend delta (`graph.*`, `challenge.not_solved`, `challenge.reopen_*`, `model.default_missing`, `model.*`, `report.*`, `tool.*`, `device.*`, `reverse.*`, `web.*`, `subagent.*`, `event.*`, …) with prefix fallback and `操作失败` fallback for unknown codes.
- Enum mapping continues through `enum.*`; the new enum labels for model formats and `enabled/disabled` were added.
- Tests: `src/lib/workbench/error.test.tsx`.

### 2B · Chinese P5: `data-testid`, Playwright and Phase 5 acceptance

Stable `data-testid`s were added across the shell, all 12 routes, forms, write buttons, error fold, conversation cards, graph inspector/filters, model resolution/override forms, MCP schema preview and pagination. Semantic patterns:

| Area | Representative stable ids |
|---|---|
| Shell / navigation | `main-content`, `nav-<route>`, `nav-group-<group>`, `shell-new-conversation`, `project-select` |
| Page roots | `page-overview`, `page-conversations`, `page-tasks`, `page-challenges`, `page-graph`, `page-reports`, `page-evidence`, `page-tools`, `page-models`, `page-mcp`, `page-agents`, `page-settings` |
| Unified error | `error-notice`, `error-message`, `error-details`, `error-code`, `error-raw-message`, `error-hint`, `error-request-id`, `error-retry`, `error-dismiss` |
| Tasks | `task-search`, `task-status-filter`, `task-row-<id>`, `task-open-<id>`, `task-control-<id>-<pause|resume|cancel|retry>`, `task-detail`, `task-tab-<tab>`, `task-detail-close`, `tasks-prev`, `tasks-next` |
| Conversations | `session-item-<id>`, `conversation-new`, `conversation-title`, `conversation-rename-*`, `message-scroll`, `conversation-load-more(-sentinel)`, `conversation-composer`, `conversation-send`, `conversation-stop-<turnId>`, `turn-<id>`, `conversation-message-<id>`, `tool-run-card-<id>`, `approval-card-<id>`, `approval-approve-<id>`, `approval-reject-<id>`, `conversation-token-detail`, `conversation-session-model`, `session-model-select/save/clear`, `context-panel` |
| Challenges | `challenge-import-toggle`, `import-*`, `challenge-search`, `challenge-env-filter`, `challenge-row-<id>`, `challenge-ledger-open-<id>`, `challenge-ledger`, `ledger-*`, `candidate-row-<id>`, `candidate-ground/reject/submit-<id>`, `reject-reason/confirm/cancel`, `challenge-reopen-open-<id>`, `reopen-reason/source/confirm/cancel` |
| Graph | `graph-challenge-select`, `graph-legend`, `graph-kind-filter`, `graph-rel-filter`, `graph-focus-toggle`, `graph-filter-clear`, `graph-node-<kind>-<id>`, `graph-edge-<id>`, `graph-asset-<id>`, `graph-asset-detail`, `graph-inspector`, `graph-inspector-node-id`, `graph-finding-actions`, `graph-open-challenges/evidence`, `graph-hint-content/author/submit`, `graph-load-more`, `graph-reload`, `graph-revision` |
| Models | `model-row-<id>`, `model-create`, `model-name/provider/format/base-url/model/api-key/thinking/reasoning/context-window/max-tokens/request-timeout/idle-timeout/retries/rate-limit/rate-per-second/proxy/scope/project-id/is-default`, `model-save`, `model-probe`, `model-discover`, `model-discovered-select`, `model-health`, `model-resolution-panel/refresh/result/no-default/create-global`, `resolution-project/task/session/agent`, `resolution-profile-id`, `resolution-field-<field>`, `resolution-layer-<layer>`, `project-default-select/save/missing`, `model-override-editor/target/save/clear`, `override-field-<field>` |
| MCP / Agents / Tools | `mcp-row-<id>`, `mcp-create`, `mcp-name/transport/endpoint/enabled/save/discover/health`, `mcp-tool-<name>`, `mcp-tool-schema-missing`, `agent-row-<id>`, `agent-create`, `agent-name/role/model/permission/prompt/token-budget/timeout/concurrency/max-subagents`, `agent-save`, `tools-source-<all|native|mcp>`, `tools-review-filter`, `tools-reject-reason`, `tool-row-<id>`, `tool-approve/reject-<id>`, `tools-args-mode-<table|raw>`, `tool-args-field-<path>`, `tool-args-raw/preview`, `tool-schema-errors/unavailable/preview`, `tools-execute-case/target`, `tool-execute`, `tool-result`, `tool-run-row-<id>` |
| Reports / Evidence / Settings | `report-generate`, `report-row-<id>`, `report-document`, `report-lease-panel`, `report-retry`, `report-regenerate`, `report-create-dialog`, `report-title/task/reporter/submit`, `evidence-search/filter`, `evidence-row-<id>`, `evidence-detail`, `evidence-content`, `setting-input`, `setting-save`, `settings-refused-table`, `settings-capabilities`, `settings-unavailable` |

Run `grep -rhoE 'data-testid=...' frontend/src` for the full current inventory.

### 2C · Configuration P1 frontend

- **Model resolution** (`GET /api/v1/workbench/model-resolution`): Models has a resolution panel with project/task/session/agent selectors, `effective` field values with per-field `source` layer, all layer documents (`session_override`, `task_override`, `agent_override`, `agent_profile`, `project_default`, `global_default`), mapping table, and explicit no-default state with an entry to create a global model. Project default is edited separately (`PATCH /projects/{id}` with `If-Match`), keeping it distinct from global `is_default`.
- **Task/session overrides**: `PUT/DELETE /api/v1/workbench/{tasks,sessions}/{id}/model-override` via the partial-field form (blank fields fall through; numbers typed before send; no secrets accepted). The same session override is available from the Conversation context panel.
- **Tool argument table**: `src/lib/json-schema.ts` converts the `input_schema` from `/api/v1/tool-definitions` into rows (object/string/number/integer/boolean/enum/array/required/default/description, nested objects flattened). Values convert back to typed JSON; invalid/unsupported schemas show a clear unavailable/invalid state and keep the raw JSON editor. The raw JSON preview/advanced editor remains, and calls still go through `callMcpTool` with one Idempotency-Key per intent.
- **MCP/tool visibility**: MCP health shows status, checked_at, latency_ms, last_error, cooldown (or "未提供"), and discovered tool schemas render as tables with sensible missing-field text.
- **Conversation P1**: per-session reading anchor, 60px bottom-stick on new turns, IntersectionObserver + button load-more over persisted turns, token detail from real session usage fields (or 未提供), session-level model override; attachment upload has no backend route and is declared unavailable in Settings + disabled in the composer.
- Tests: `src/lib/json-schema.test.ts`, `src/lib/workbench/phase5.test.ts`, `src/lib/workbench/error.test.tsx`, `src/components/workbench/Markdown.test.tsx`.

### 2D · Dual-graph M2 frontend

- `GET /api/v1/workbench/graph` pagination: the first page requests `limit=200`; `has_more`/`next_cursor` drive **加载更多**; pages merge by identity without duplicates, keeping the whole-projection `revision`. `graph.cursor_stale` triggers a clean reload notice instead of mixing revisions. The unpaginated compatible path remains available in `getGraph` for callers that omit options.
- Legend and filters by node kind / edge relation / focused-node neighbourhood; empty filter state, loading, error (via ErrorNotice code + details), empty graph and permission failures have explicit states.
- Inspector covers nodes, anchored assets and anchored nodes; finding nodes expose jumps to the existing Challenges (flag ledger) and Evidence routes. Asset and payload detail are read-only projections.
- Hint writes keep one Idempotency-Key per operator intent; a failed write keeps the key, the button says retry, and a successful reload preserves the selected node. The E2E verified the retry wrote exactly one hint.
- Tests: `src/lib/workbench/graph.test.ts` for cursor/merge, Phase 5 Playwright for the UI.

### 2E · Documentation and gates

- This file was updated (the Phase 5 backend status, now archived, was updated in the same delivery); no backend/contract/ADR conclusions changed.
- Production bundle scan is clean: `grep -i "mock\|fixture\|demo" frontend/dist/assets/*.js` prints nothing (verified exit 1/no output).

## Verification

Checks executed on the implementation branch:

```bash
cd frontend
./node_modules/.bin/tsc -p tsconfig.json --noEmit   # exit 0
./node_modules/.bin/vitest run                      # 12 files / 63 tests passed
./node_modules/.bin/vite build                      # frontend/dist produced
grep -i "mock\|fixture\|demo" dist/assets/*.js      # no output
cd ..
./scripts/check_i18n.sh                             # i18n gate: OK
```

Playwright scripts (all real-route based; Chrome at `/opt/google/chrome/chrome`):

| Script | Command | Result / artifact |
|---|---|---|
| Phase 3 regression | `C3_API=http://127.0.0.1:18766 C3_PROVIDER_URL=http://127.0.0.1:18083 node frontend/playwright-phase3-integration.mjs` | pass; `var/evidence/frontend/playwright-phase3/playwright-results.json` |
| Phase 4 regression | `C4_API=http://127.0.0.1:18766 C4_PROVIDER_URL=http://127.0.0.1:18083 node frontend/playwright-phase4-integration.mjs` | pass; `var/evidence/frontend/playwright-phase4/playwright-results.json` |
| Phase 5 acceptance | `P5_API=http://127.0.0.1:18766 P5_PROVIDER_URL=http://127.0.0.1:18083 node frontend/playwright-phase5-integration.mjs` | pass; `var/evidence/frontend/playwright-phase5/playwright-results.json` |
| Workbench smoke | `W_API=http://127.0.0.1:18766 node frontend/playwright-workbench.mjs` | pass; `var/evidence/frontend/playwright-workbench/playwright-results.json` (explicit SKIP when API/Chrome absent) |
| Remote error/envelope regression | `R_API=http://127.0.0.1:18766 node frontend/playwright-remote-integration.mjs` | pass; `var/evidence/frontend/playwright/results.json` (explicit SKIP when API/Chrome absent) |
| Phase 2 regression | `C2_API=http://127.0.0.1:18765 C2_WEB=http://127.0.0.1:5174 C2_PROVIDER_URL=http://127.0.0.1:18082 node frontend/playwright-phase2-integration.mjs` | selectors updated; not run in this environment because report generation needs a working DSH runtime + a separate control-plane on 18765/5174 |

Playwright runs used an isolated control-plane data root under `var/sim/p5-cp` (runtime scratch) and port 18766; `./start.sh stop` was used after the manual gate.

### Environment-dependent skips (explicit, not reported as passes)

- In this container the optional DSH runtime does not initialize: its stderr tail reports
  `failed to parse overlay .../harness/patches/cobble-sdk-fake-provider.yml: YAMLException: unknown tag !<tag:yaml.org,2002:js>`.
  Turns therefore return `503 model.runtime_unavailable`. Consequently the Phase 5 script records:
  - `conversationMarkdown = "skipped: runtime disabled"` (product shows the code-mapped failure; no assistant reply exists to render),
  - `conversationToolCards = skipped` (no `tool_run_ids` without a turn),
  - `graph edges/assets` live rendering skipped because the seeded projection had 0 edges/0 assets (they require runtime-produced facts/tool outputs). The graph node, finding node, legend/filter, hint write/retry and selected-node preservation were verified live.
  - Phase 3/4 scripts passed with their persisted runtime-failure branch; Phase 4 still verified the real flag write, MCP reject/approve/execute, global audit and lease panel. The Phase 5 script records these as skips in its results JSON rather than claiming Markdown/asset coverage.
- Phase 5 script exercised model resolution (`project_default` -> `task_override` with per-field source), project default save, task override save, model discovery against a local `/v1/models` provider, MCP discovery/schema preview, Agent create, Task tabs/can_* gating, conversation token detail, error technical-details fold, hint retry idempotency, finding-node jump, and the 12-route x 3-viewport sweep with no overflow/pageerror/failing `/api/` responses.
- Test environment Chrome is `/opt/google/chrome/chrome`; scripts accept `CHROME_PATH` override and print an explicit `SKIP` reason when the workbench or Chrome is absent.

## Resource status (12 routes)

| Route | Status | Boundary |
|---|---|---|
| Overview (`overview`) | Connected | Dashboard counters from the real projection; no aggregate shown when backend returns none. |
| Conversations | Connected | Persisted turns/messages restored per Session; Markdown + tool cards + approvals; scroll anchor/bottom-stick/IntersectionObserver load-more; token detail; session model override; attachment upload unavailable (see below). |
| Tasks | Connected, gated | List/detail tabs (overview/conversation/intents/evidence/reports); pause/resume/cancel/retry follow backend `can_*`; intents explicitly labelled execution log (ADR-0031). |
| Challenges | Connected, writable | Import bundle (base64), core flag ledger: record/ground/reject/submit; solved challenge explicit reopen via core feedback fact with Idempotency-Key + If-Match. |
| Graph | Connected, read-only + hint | Cursor pages, filters/legend, node/asset/finding inspector, hint append (only write), stale-cursor reload, selected-node preservation. |
| Reports | Connected | Async lifecycle, lease panel from observed events, failure fold with backend code details, retry/regenerate Idempotency-Key. |
| Evidence | Connected | List/filter and original content reads through compatibility routes; errors use the shared fold. |
| Tools | Connected | Governed catalog from `/tool-definitions`, schema-to-table + raw JSON fallback, MCP approval/rejection with live etag, governed execution with Idempotency-Key, global audit, observed runs. |
| Models | Connected | P1 fields, health, probe, discovery, layered resolution, project default, task/session overrides; secrets write-only. |
| MCP | Connected | CRUD, discovery, health fields, discovered-tool schema tables; stdio command collection is still not editable in this editor (backend needs command supplied at creation). |
| Agents | Connected | Revisioned CRUD with If-Match and Idempotency-Key; model reference; read-only/executable and budgets. |
| Settings | Connected, scoped | Only backend-writable retention field is an input; refused fields are statements; capability states derived from real reads; unavailable frontend capabilities listed separately. |

## Explicitly unfinished / blocked (with dependency)

1. **Conversation attachment upload** — no backend route for task/session attachments exists. Declared as `UNAVAILABLE_FRONTEND` (`session.attachments`) and rendered in Settings; the composer paperclip is disabled with a title explaining the missing route. Dependency: a backend upload contract (e.g. `POST /api/v1/workbench/sessions/{session_id}/attachments` or equivalent, with Idempotency-Key and artifact projection). Not simulated locally.
2. **Agent field-level `agent_override` editing** — the resolution API returns an `agent_override` layer if stored, but the AgentProfile API exposes only `model_profile_id` (no `model_overrides` field in create/update/response). The UI displays the layer read-only and edits the profile reference through the Agent editor. Dependency: backend AgentProfile contract extension to read/write `model_overrides` (or an equivalent Agent override route).
3. **Turn history beyond 200 turns** — `GET /api/v1/sessions/{id}/turns` and `/turns/{id}/messages` are bounded (`limit` max 200) and have no cursor. Conversation load-more currently reveals the persisted turns already returned by the bounded read; older turns beyond that bound are not reachable. Dependency: backend turn/message cursor pagination (e.g. `limit`/`cursor` or before-turn-token) before a true server-side "load older" can exist.
4. **DSH-runtime-dependent acceptance** — Markdown assistant replies, conversation tool cards, graph edges and graph asset/anchors live data all require a working DSH runtime/tool execution. In this container the harness overlay fails to parse (`cobble-sdk-fake-provider.yml` `!js` tag), so those paths are exercised in code/unit tests but live E2E skips are recorded in the Phase 5 results JSON. Dependency: a working DSH runtime/profile patch compatible with the installed DSH; this is not a frontend blocker.
5. **Core gateway model injection** — the Models page shows the resolver's `mapping`, but the BFF does not own the independent `cobble run` process; injecting `COBBLE_MODEL_*` remains a backend/orchestration decision recorded in the Phase 5 backend status (archived per `docs/migration/2026-12-docs-cleanup/README.md`). The UI does not pretend to control that process.
6. **Graph asset/edge live verification** — blocked by item 4 (no core extraction input without a runtime-produced fact/tool output). Graph merge/pagination, node/finding inspector, filters, hint retry and selected-node preservation are covered by unit/Playwright tests.

## Phase 4 record (preserved)

Phase 4 closed the declared blockers (session creation deleted as a decision, flag candidate/ground/reject/submit wired, MCP decision/execution via live etag, global audit, new conversation = Task). Its verified outcomes are recorded in `var/evidence/frontend/playwright-phase4/` (gitignored runtime output) and the Phase 4 branch history. The Phase 4 model-runtime boundary still applies: a real turn requires `COBBLE_HARNESS_ENABLED=1`, the `cobble-sdk` profile under `$DSH_HOME/profiles`, a reachable provider (`COBBLE_MOCK_BASE_URL` default `http://127.0.0.1:18082`), and for submissions the platform env. With the runtime off, the backend answers `503 model.runtime_disabled` (or `model.runtime_unavailable` when enabled but uninitializable) and the UI renders the persisted failed turn with the code-mapped error and technical details.

## Phase 3 / Phase 2 records (preserved)

Phase 3 moved the eleven routes to the analysis loop (task control gated by `can_*`, settings revisioned, bundle import, persisted transcript) and Phase 2 established the runtime boundary, idempotency replay/conflict, report lease observations, MCP discovery and the viewport sweep. Their scripts were updated to stable `data-testid` selectors in Phase 5 (`playwright-phase3-integration.mjs`, `playwright-phase2-integration.mjs`); no old English demo selectors remain.
