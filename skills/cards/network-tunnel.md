---
id: network-tunnel
title: Network path and tunnel triage
tags: [network, tunnel, proxy, pivot]
priority: 66
max_chars: 2400
---

# Goal
Use network path and tunnel triage to produce one decisive, grounded next fact.

# Sequence
1. Record DNS, routing, ports, and protocol hierarchy from provided data.
2. Use only challenge-authorized addresses.
3. Prefer a lightweight proxy over a resident tunnel service.

# Facts
Emit: [network], [dns], [port], [tunnel].

# Stop
One decisive fact is grounded, or two passes add no new fact.
