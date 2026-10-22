---
id: failure-recovery
title: Tool and model failure recovery
tags: [failure, timeout, oom, retry, budget]
priority: 80
max_chars: 2200
---

# Classification
- Network/model timeout or 429: bounded exponential backoff with jitter.
- Business `err`: map to state transition; do not retry as network.
- OOM/timeout/resource limit: mark this tool variant exhausted, choose a cheaper projection.
- Invalid path/schema: fail the intent; do not retry with altered user input.
- Login required: transition LOGIN, then retry once.

# Limits
- Same tool+argument shape: at most 2 attempts.
- Same category: at most 3 consecutive failures.
- Challenge token or wall-clock budget exhausted: park and record reason.

# Output facts
Tag as `[error]`, `[budget]`, `[degraded]`, `[parked]`.
