---
id: business-logic
title: Business logic audit
tags: [web, logic, workflow, authz]
priority: 72
max_chars: 2400
---

# Goal
Use business logic audit to produce one decisive, grounded next fact.

# Sequence
1. List actors, objects, states, and allowed transitions.
2. Compare object ids and permissions before and after login.
3. Test one missing-auth or sequence-bypass hypothesis.

# Facts
Emit: [workflow], [actor], [object], [authz].

# Stop
One decisive fact is grounded, or two passes add no new fact.
