---
id: web-recon
title: Authorized web reconnaissance
tags: [web, recon, endpoint, fingerprint]
priority: 80
max_chars: 2400
---

# Goal
Use authorized web reconnaissance to produce one decisive, grounded next fact.

# Sequence
1. Request root, robots, common config paths, and challenge URLs only.
2. Record headers, status, framework hints, and cookie attributes.
3. Parse links, forms, scripts, comments, and API routes.
4. Never crawl outside the authorized host and port.

# Facts
Emit: [endpoint], [version], [form], [cookie].

# Stop
One decisive fact is grounded, or two passes add no new fact.
