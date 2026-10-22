---
id: deobfuscation
title: Binary and script deobfuscation
tags: [obfuscation, reverse, control-flow, vm]
priority: 78
max_chars: 2400
---

# Goal
Use binary and script deobfuscation to produce one decisive, grounded next fact.

# Sequence
1. Record packer signature, section entropy, and suspicious imports.
2. Recover strings and constants before full decompilation.
3. Map indirect branches for one entry function at a time.
4. For a custom VM, recover opcode table and dispatch loop first.

# Facts
Emit: [obfuscation], [entropy], [transform], [dispatcher].

# Stop
One decisive fact is grounded, or two passes add no new fact.
