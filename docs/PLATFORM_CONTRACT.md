# Cobble Contest Platform Contract

> Scope correction (2026-10-31): this is an external platform adapter contract only. It does not define Workbench sessions, UI state, local task authority, report storage, or LLM/MCP configuration. Those are governed by `docs/ARCHITECTURE_REALIGNMENT.md` and ADR-0029. Platform responses must be normalized by Cobble core and must not become a second workbench fact source.

This document defines the boundary between Cobble and a contest platform. The
mock platform in testing/mockplatform implements this contract without
importing or inspecting Cobble internals.

## Boundary

Cobble may depend only on:

* the HTTP endpoints below;
* environment configuration for credentials, endpoint paths, and timing;
* challenge documents returned by the platform.

The platform implementation may not depend on:

* Cobble packages under internal/ or cmd/;
* Cobble SQLite tables, workdirs, session logs, or model audit files;
* Cobble deployment scripts or process supervision.

There must be no mock-only branch in Cobble. The same client code must work
against the archived contest platform and the mock platform.

## Authentication

POST {login} uses an application/x-www-form-urlencoded body with uid and pass.
A successful response has err: null and returns uid and sig. It also sets the
uid and sig cookies. Later requests authenticate with both cookies.

Business responses use an err-first envelope. A non-null err is a platform
business result, not a transport failure.

## Challenge List

GET {list}?problem_type=CTF returns challenge summaries. The archived platform
uses desc, tag, pid, score, already_solved, and solved_nth. An empty problems
array means that no challenges are currently published.

## Challenge Detail

GET {query}?pid=<pid> returns the full challenge document with the archived
field names: desc, tag, enable_submit_flag, and already_solved. Attachment
links are Markdown links in desc. A platform may alternatively return a
structured attachments array; Cobble supports both.

## Attachment Download

Attachment URLs use GET {download}/<filename>. A platform must serve bytes with
an explicit content length. Cobble enforces same-origin or explicitly
whitelisted hosts and rejects path traversal.

## Flag Submission

POST {submit} uses form fields pid and flag. Important business results are:

* accepted: err is null, with the awarded score;
* wrong flag: err is wrong_flag;
* previously solved: err is already_solved;
* unknown problem: err is not_found.

Cobble treats already_solved as accepted and never resubmits an accepted
candidate after a restart.

## Mock Scenario Format

A scenario describes independent rounds. Each round contains round_id,
debug_seconds, running_seconds, and an array of challenge documents. PIDs must
be globally unique. A legacy fixture with only challenges is accepted as one
unlimited round. round_size may be used with a flat challenges array to split
rounds.

mock_flag, expected_flags, and attachment are mock-only fields and are never
returned by platform endpoints. The HTTP response exposes the attachment
through a rewritten download link in desc.

## Mock Control API

Control endpoints are mock-only and are not part of the contest contract:

* GET /healthz: readiness probe;
* GET /__mock/phase: current round, phase, remaining seconds, and PIDs;
* POST /__mock/advance?seconds=N: advance a manual-mode scheduler;
* GET /__mock/stats: per-round call and submission statistics;
* GET /__mock/flags: expected flags for test orchestration.

Phases are debug, running, and ended. During debug and ended, list returns no
problems. Query and download are rejected with round_not_active. Submission is
rejected with round_not_started during debug and round_ended after the final
round.

## Compatibility

scripts/mock_contest_platform.py remains a stable CLI shim. Existing flags and
the MOCK_PLATFORM_READY startup line continue to work. The implementation now
lives in testing/mockplatform, which can be started and tested independently
of Cobble.
