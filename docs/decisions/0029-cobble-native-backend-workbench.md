# 0029: Cobble-native Backend with a DSH-like Workbench

- Status: accepted
- Date: 2026-10-31
- Owners: Cobble maintainers
- Supersedes: none
- Constrains: 0001, 0007, 0008, 0010, 0017, 0026, 0027, 0028

## Context

ADR-0026 established Cobble's native runtime as the platform core. A later implementation moved task execution and state into the Python control plane and let DSH run tools directly. A same-challenge measurement showed 39 DSH-internal tool calls, zero Cobble ToolBroker records, 6.26x token consumption, and a provider error that was incorrectly recorded as a completed call.

The workbench also diverged from DSH/ARTEX/CyberStrikeAI interaction models: it lacks session-first chat, central model/MCP/agent configuration, durable reports, and a stable dashboard.

## Decision

Cobble core is the sole backend authority.

- Go Cobble owns challenge, task, session binding, model usage, tools, approvals, artifacts, evidence, candidate flags, submissions, reports, and audit.
- The workbench consumes a stable Cobble Workbench API. It may be served by a Go API or a temporary BFF, but the BFF cannot own duplicate business facts.
- DSH is optional and reduced to model-provider adaptation, streaming inference, Agent turns, and structured tool intents.
- DSH built-in shell, filesystem, and network tools must be disabled in product runtime. Tool intents return to Cobble ToolBroker for allowlist, schema, approval, leases, limits, artifacts, evidence, and audit.
- DSH Session logs are runtime evidence, not the authoritative task, usage, or evidence store.
- LLM, MCP, and Agent configuration are backend resources with validated CRUD APIs, masked credentials, connection tests, versions, and audit.
- Report generation uses a dedicated read-only Reporter AgentProfile and produces a durable Markdown Report Artifact.
- The workbench follows the information architecture in `docs/WORKBENCH_UX_SPEC.md`: dashboard, conversations, tasks, challenges, reports, evidence, tools, models, MCP, agents, settings.
- ARTEX, CyberStrikeAI, and DSH Web UI are UX/architecture references; their source and domain models are not copied wholesale.

## Alternatives considered

### Keep control-plane as the backend

Rejected: it already duplicates task, usage, evidence, and tool state, and produces untraceable execution.

### Let DSH own the agent loop and tools

Rejected: this bypasses Cobble policy, approvals, evidence materialization, and usage accounting.

### Directly reuse DSH Web UI

Rejected as the first step: DSH UI is coupled to DSH state and plugins. Cobble can reuse interaction patterns, but must keep its own domain API and persistence.

### Copy ARTEX or CyberStrikeAI

Rejected: both have mature interaction patterns but different security-operation domains and data models. Cobble adopts patterns selectively.

## Consequences

### Positive

- One execution and truth boundary.
- Traceable tool calls and evidence.
- Correct token/error semantics.
- Centralized model/MCP/Agent configuration.
- Session-first workbench and durable reports.

### Negative

- The existing control-plane task/evidence APIs require migration.
- DSH integration becomes narrower and may be disabled until the ToolBroker bridge exists.
- Existing workbench UI and smoke fixtures cannot be reused as production semantics.

### Security and privacy

- No model receives an ungated shell.
- Credentials are write-only in APIs and stored outside normal configuration files.
- MCP tools are governed like native tools.
- Report agents are read-only by default.

## Migration and compatibility

1. Freeze new control-plane-owned domain facts.
2. Define the Cobble Workbench API and compatibility adapter.
3. Route DSH tool intents through ToolBroker or disable execution.
4. Correct usage/error/completion semantics before adding dashboards.
5. Rebuild UI around Session/Conversation and configuration pages.
6. Introduce Report and Submission resources.
7. Retire duplicate control-plane persistence after projection parity.

Existing ADRs remain historically valid where they do not conflict with this decision. Their APIs may be retained only as projections or adapters.

## Verification

- Same-challenge test records every tool in Cobble ToolBroker and zero unapproved DSH shell calls.
- Provider usage appears in Cobble accounting with no zero overwrite.
- Provider errors mark Task, Session, ToolRun, and Report states correctly.
- UI can configure LLM/MCP/Agent resources and test them without editing YAML.
- A dedicated Reporter generates a durable Markdown Artifact.
- Refresh/restart/replay produce identical Session, Task, Evidence, Usage, and Report state.
- Desktop and mobile Playwright checks pass without console errors or horizontal overflow.
