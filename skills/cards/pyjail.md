---
id: pyjail
title: Python sandbox escape reasoning
tags: [pyjail, python, sandbox]
priority: 72
max_chars: 2400
---

# Goal
Use python sandbox escape reasoning to produce one decisive, grounded next fact.

# Sequence
1. Record available functions, imports, filters, and exceptions.
2. Trace one allowed object to a needed primitive.
3. Prefer reading the flag path over command execution.

# Facts
Emit: [jail], [builtin], [filter], [primitive].

# Stop
One decisive fact is grounded, or two passes add no new fact.
