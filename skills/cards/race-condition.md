---
id: race-condition
title: Race and TOCTOU testing
tags: [web, race, concurrency]
priority: 66
max_chars: 2400
---

# Goal
Use race and toctou testing to produce one decisive, grounded next fact.

# Sequence
1. Identify a reversible state transition and reset condition.
2. Send at most 10 parallel requests.
3. Record request ids, order, and resulting state.

# Facts
Emit: [endpoint], [state], [race], [evidence].

# Stop
One decisive fact is grounded, or two passes add no new fact.
