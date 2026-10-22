---
id: binary-reverse
title: ELF/PE first-pass reverse
tags: [binary, elf, pe, reverse, upx, radare2]
priority: 90
max_chars: 3000
---

# Goal
Recover architecture, format, symbols, strings, packing, and a likely execution path.

# Sequence
1. `rabin2 -I` and `-l`; record format, arch, canary, PIE, NX, symbols.
2. `strings` with length >= 5 and a fixed byte cap; filter URLs, paths, flags, commands.
3. If packed: run UPX test/list; unpack only into the challenge directory.
4. `radare2` one project: `aaa`, then `afl`, `iz~flag`, entry-point disassembly.
5. Prefer function-level inspection over whole-program decompilation.

# Resource rules
- Start with 280 MB address-space cap and 90 s timeout.
- If output exceeds cap, keep only head/tail and matching lines.
- Do not run Ghidra.

# Grounding
A candidate flag must appear literally in stdout/stderr or a derived file line before submission.

# Stop
Architecture and interesting function list are known, or three commands produce no new fact.
