---
id: sql-injection
title: SQL injection testing
tags: [web, sql, sqli, database]
priority: 72
max_chars: 2400
---

# Goal
Use sql injection testing to produce one decisive, grounded next fact.

# Sequence
1. Record baseline status, response, timing, and error shape.
2. Test one parameter with one quote class and a canary.
3. Compare against baseline before escalation.
4. Avoid destructive SQL and broad sqlmap runs.

# Facts
Emit: [endpoint], [param], [injection], [database].

# Stop
One decisive fact is grounded, or two passes add no new fact.
