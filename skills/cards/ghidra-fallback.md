---
id: ghidra-fallback
title: Ghidra constrained fallback
tags: [ghidra, reverse, decompile, binary, fallback]
priority: 96
max_chars: 2400
---

# Goal
Use ghidra constrained fallback to produce one decisive, grounded next fact.

# Sequence
1. Use only after rabin2/radare2 metadata and strings are complete.
2. Confirm radare2 cannot recover the key control flow or pseudocode.
3. Select at most 10 key functions by imports, strings, or entry distance.
4. Run headless analysis with capped JVM and SerialGC; export only selected facts.
5. Delete the temporary project and release the single-instance lock.

# Facts
Emit: [ghidra], [function], [pseudocode], [xref], [budget].

# Stop
One decisive fact is grounded, or two passes add no new fact.
