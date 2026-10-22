---
id: memory-forensics
title: Memory image triage
tags: [forensics, memory, volatility]
priority: 70
max_chars: 2400
---

# Goal
Use memory image triage to produce one decisive, grounded next fact.

# Sequence
1. Record image size, architecture, and OS profile hint.
2. Enumerate process names and command lines in an index-only pass.
3. Inspect strings only for one selected process or file object.

# Facts
Emit: [memory], [profile], [process], [artifact].

# Stop
One decisive fact is grounded, or two passes add no new fact.
