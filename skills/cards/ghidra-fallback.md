---
id: ghidra-fallback
title: Heavy decompiler fallback (Ghidra)
tags: [ghidra, reverse, decompile, binary, fallback]
priority: 70
max_chars: 2400
---

# Goal
Use Ghidra only as a late, bounded fallback after lighter analysis fails to answer the current question.

# Sequence
1. Use only after metadata, strings, objdump/byte inspection, radare2, and focused scripts have not recovered the needed control flow.
2. State why the lighter tools were insufficient before invoking Ghidra.
3. Select at most 10 key functions by imports, strings, or entry distance.
4. Run headless analysis with capped JVM and SerialGC; export only selected facts.
5. Delete the temporary project and release the single-instance lock.

# Facts
Emit: [ghidra], [function], [pseudocode], [xref], [budget].

# Stop
One decisive fact is grounded, or two passes add no new fact.
