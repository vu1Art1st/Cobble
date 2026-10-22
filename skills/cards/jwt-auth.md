---
id: jwt-auth
title: JWT and session token triage
tags: [web, jwt, auth, session]
priority: 72
max_chars: 2400
---

# Goal
Use jwt and session token triage to produce one decisive, grounded next fact.

# Sequence
1. Decode header and payload without trusting claims.
2. Record algorithm, key id, issuer, audience, expiry, and signature length.
3. Test only one weakness hypothesis per round.

# Facts
Emit: [token], [algorithm], [claim], [auth].

# Stop
One decisive fact is grounded, or two passes add no new fact.
