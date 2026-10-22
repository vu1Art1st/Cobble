---
id: deserialization
title: Deserialization surface triage
tags: [web, deserialization, java, php, python]
priority: 70
max_chars: 2400
---

# Goal
Use deserialization surface triage to produce one decisive, grounded next fact.

# Sequence
1. Identify magic bytes, serialization format, language, and framework.
2. Search local class metadata for known gadgets.
3. Prefer a harmless canary over remote execution.

# Facts
Emit: [format], [framework], [gadget], [canary].

# Stop
One decisive fact is grounded, or two passes add no new fact.
