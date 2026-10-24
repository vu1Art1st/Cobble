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
4. Prefer lightweight structured disassembly first: `objdump -x`, `-h`, `-d -M intel`, `-s -j` for PE/ELF headers, sections, instructions, and raw bytes.
5. Use `radare2` for xrefs, function listing, and targeted disassembly once strings/imports point to likely code.
6. For serial/key or input checkers, transcribe the complete comparison loop and compute the expected input for the supplied name; use `unicorn` inside `python_script` when instruction semantics are clearer than static constants.
7. If lightweight disassembly and focused scripts are still ambiguous, use the bounded Ghidra fallback for selected functions and export pseudocode.

# Resource rules
- Start with 280 MB address-space cap and 90 s timeout.
- If output exceeds cap, keep only head/tail and matching lines.
- Numeric constants usually cover only part of the expected input; account for generated digits and all compared bytes.

# Grounding
A candidate flag must be derived independently from challenge bytes. Do not print a guessed flag from a model-authored script and treat that as evidence.

# Stop
Architecture and interesting function list are known, or three commands produce no new fact.
