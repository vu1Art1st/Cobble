---
id: web-logic
title: Authorized web surface analysis
tags: [web, http, endpoint, auth, logic]
priority: 70
max_chars: 2600
---

# Scope
Only URLs or host:port values returned by the platform challenge detail are authorized.

# Sequence
1. `curl -i` the root once; record headers, status, content type, and framework hints.
2. Parse HTML for forms, links, scripts, and comments.
3. Probe at most the provided endpoints and a fixed small common-path list.
4. Preserve cookies separately from response text.
5. Test one hypothesis per request; do not run broad crawls.

# Prohibitions
- No DNS/external lookup outside the provided target.
- No browser engine.
- No unbounded directory brute force.

# Facts
Tag as `[endpoint]`, `[version]`, `[credential]`, `[config]`, `[network]`.

# Stop
Technology and one testable endpoint set are known, or three probes produce no new fact.
