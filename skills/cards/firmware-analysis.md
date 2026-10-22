---
id: firmware-analysis
title: Firmware extraction triage
tags: [firmware, embedded, binwalk, squashfs]
priority: 76
max_chars: 2400
---

# Goal
Use firmware extraction triage to produce one decisive, grounded next fact.

# Sequence
1. Record signature, entropy map, and embedded filesystem signatures.
2. Extract one filesystem layer under quota.
3. Search init scripts, /etc, web roots, and configs for secrets.
4. Identify architecture from binaries.

# Facts
Emit: [firmware], [architecture], [filesystem], [config].

# Stop
One decisive fact is grounded, or two passes add no new fact.
