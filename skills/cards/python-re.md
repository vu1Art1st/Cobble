---
id: python-re
title: Python artifact triage
tags: [python, pyc, reverse, source]
priority: 74
max_chars: 2400
---

# Goal
Use python artifact triage to produce one decisive, grounded next fact.

# Sequence
1. Identify source, wheel, zipapp, .pyc, or frozen executable.
2. Extract archive members with path validation.
3. Search source for network, subprocess, eval, pickle, and flag literals.
4. Disassemble only suspicious bytecode functions; never execute challenge code.

# Facts
Emit: [python], [artifact], [function], [network].

# Stop
One decisive fact is grounded, or two passes add no new fact.
