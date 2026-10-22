---
id: disk-forensics
title: Disk and partition triage
tags: [forensics, disk, partition]
priority: 68
max_chars: 2400
---

# Goal
Use disk and partition triage to produce one decisive, grounded next fact.

# Sequence
1. Record partition layout and filesystem signatures.
2. Build a filename and timestamp index.
3. Extract only challenge-relevant files or carved signatures.

# Facts
Emit: [disk], [filesystem], [file], [timeline].

# Stop
One decisive fact is grounded, or two passes add no new fact.
