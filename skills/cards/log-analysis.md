---
id: log-analysis
title: Log timeline and anomaly triage
tags: [log, forensics, timeline, anomaly, siem]
priority: 80
max_chars: 2600
---

# Goal
Turn a large log into a small set of timeline, actor, and anomaly facts.

# Sequence
1. Identify format: plain text, JSONL, CSV, syslog, Apache/Nginx, auth, or mixed.
2. Extract timestamp, level, actor, source IP, action, and object into a normalized index.
3. Build counts by actor, action, IP, status, and hour.
4. Find first/last occurrence of high-risk actions and sequence breaks.
5. Only then inspect the exact original lines for the top anomalies.

# Resource rules
- Never read the whole file into model context.
- Stream and aggregate; store only bounded summaries.
- Prefer field-level statistics over full-text grep.

# Facts
Emit: `[format]`, `[timeline]`, `[actor]`, `[ip]`, `[anomaly]`, `[sequence]`.

# Stop
One suspicious sequence or actor is grounded, or two passes add no new fact.
