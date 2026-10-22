---
id: nosql-injection
title: NoSQL injection triage
tags: [web, nosql, mongodb]
priority: 68
max_chars: 2400
---

# Goal
Use nosql injection triage to produce one decisive, grounded next fact.

# Sequence
1. Record input format and backend error differences.
2. Test one operator substitution.
3. Avoid destructive or bulk extraction operators.

# Facts
Emit: [endpoint], [param], [operator], [database].

# Stop
One decisive fact is grounded, or two passes add no new fact.
