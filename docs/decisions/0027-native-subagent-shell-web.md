# 0027: Native SubAgent, Shell, and Web Capabilities

- Status: accepted
- Date: 2026-10-29

## Context

CairnRE/DSH exposes SubAgent, shell, and web execution. These capabilities are
useful for authorized CTF analysis, but exposing them outside ToolBroker would
duplicate approval, artifact, audit, and process governance.

## Decision

SubAgent, Shell, and Web are first-class native Cobble tool namespaces:

- `subagent.spawn`, `subagent.status`, and `subagent.cancel` operate only on
  Case-scoped task records and enforce a configurable active-child limit.
- `shell.run` uses the configured shell in one Case work directory. It requires
  `r3` approval, holds the `process` writer lane, has a hard timeout, minimal
  environment, bounded output, and persists stdout/stderr as an Artifact.
- `web.fetch` uses a policy client. It supports HTTP/HTTPS GET/POST, validates
  every redirect target, rejects public addresses unless explicitly enabled, and
  bounds response size. It requires `r2` approval and writes the response as an
  Artifact with bounded Evidence.
- Models see only structured tool requests. They never receive an ungated exec
  path, and the contest/mini profiles do not expose these full-profile tools.

## Consequences

Higher-risk capabilities become reviewable and replayable rather than absent.
The UI uses the existing ToolBroker approval and timeline flow. Persistent shell
sessions and browser automation remain future adapters; they must preserve the
same schemas, leases, approval, and artifact rules.
