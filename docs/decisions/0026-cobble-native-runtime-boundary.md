# 0026: Keep Cobble's Native Runtime as the Platform Core

- Status: accepted
- Date: 2026-10-29

## Context

CairnRE integrates DeepSeek Harness (DSH), pi-ai provider plugins, FastAPI, React,
and native Cobble contest scheduling. Bundling the complete DSH runtime and its
provider stack would add hundreds of megabytes, duplicate Cobble's model gateway
and session log, and create a second agent/tool security boundary.

The first migration experiment imported the workbench sources successfully, but
also showed that `dsh_runtime.py` imported `deepseek_harness` at module load even
when `harness.enabled` was false. That made a nominal optional dependency a
startup requirement.

## Decision

Cobble's Go state machine, worker, grounding, gateway, session log, SQLite state,
and submission ledger remain the authoritative runtime for all profiles.

- Full adds FastAPI, React, Case/Task/Artifact/Evidence/Approval/Audit, and native
  automation capabilities.
- Contest runs the existing Cobble orchestrator without FastAPI or React.
- Mini uses the same core and SQLite schema with a 1 GB tool/resource subset.
- DSH and pi-ai are not vendored, imported by the core startup path, or included
  in default release artifacts.
- An external DSH adapter, when installed, must implement a narrow `AgentHarness`
  boundary and run as an optional process. Provider wiring remains upstream.
- Capability contracts and storage semantics may be extracted from CairnRE; the
  upstream DSH core and provider adapters must not be forked.

## Consequences

Core imports and tests must pass when `deepseek_harness` is unavailable. DSH
configuration is valid only when explicitly enabled with the optional extra.
Workbench session data is projected from Cobble session/evidence events instead
of making DSH Session Log mandatory.

## Verification

- Core import test blocks `deepseek_harness` and imports `cobble.app`.
- `profiles/full.yaml`, `contest.yaml`, and `mini.yaml` encode dependency bounds.
- Cobble Go tests remain independent from Python/Node/DSH.
